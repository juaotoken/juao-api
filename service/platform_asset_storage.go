package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"
)

const (
	assetOSSPrefix         = "assets/"
	assetURLDownloadCap    = 1024 * 1024 * 1024
	assetSimultaneousParts = 4
)

// AssetStorage is the server-side object storage behind the platform asset
// library. A nil *AssetOSS means asset storage is not configured.
type AssetStorage interface {
	Put(ctx context.Context, key string, body io.Reader, size int64, contentType string) error
	// DeletePrefix permanently removes every object version and delete
	// marker under prefix. The bucket has versioning enabled, so a plain
	// delete would only hide the file while its old version stays billed
	// and anonymously downloadable by version id.
	DeletePrefix(ctx context.Context, prefix string) error
	PublicURL(key string) string
	// PresignGet returns a time-limited download URL for an object that must
	// not be publicly enumerable (export files contain user log details).
	PresignGet(ctx context.Context, key string, expires time.Duration) (string, error)
}

var ErrAssetStorageDisabled = errors.New("asset storage is not configured (OSS_BUCKET / OSS_ACCESS_KEY_ID / OSS_ACCESS_KEY_SECRET)")

type AssetOSSConfig struct {
	Bucket          string
	Endpoint        string
	Region          string
	AccessKeyID     string
	AccessKeySecret string
	PublicBase      string
	UseInternal     bool
}

var assetStorage AssetStorage
var assetPublicBase string

// GetAssetStorage returns the configured asset storage, or nil when the
// operator has not configured OSS yet.
func GetAssetStorage() AssetStorage {
	return assetStorage
}

// InitAssetStorage wires OSS from process configuration. Unset settings leave
// asset storage disabled instead of failing startup, so an upgrade does not
// need the OSS bucket to exist first.
func InitAssetStorage(cfg AssetOSSConfig) error {
	if cfg.Bucket == "" || cfg.AccessKeyID == "" || cfg.AccessKeySecret == "" {
		assetStorage = nil
		return nil
	}
	newClient := func(endpoint string) *oss.Client {
		sdkCfg := oss.LoadDefaultConfig().
			WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.AccessKeySecret)).
			WithUseInternalEndpoint(cfg.UseInternal)
		if cfg.Region != "" {
			sdkCfg = sdkCfg.WithRegion(cfg.Region)
		}
		if endpoint != "" {
			sdkCfg = sdkCfg.WithEndpoint(endpoint)
		}
		return oss.NewClient(sdkCfg)
	}
	client := newClient(cfg.Endpoint)
	publicBase := strings.TrimSuffix(cfg.PublicBase, "/")
	if publicBase == "" {
		publicBase = "https://" + cfg.Bucket + "." + strings.TrimPrefix(cfg.Endpoint, "https://")
		if cfg.Region != "" && cfg.Endpoint == "" {
			publicBase = "https://" + cfg.Bucket + ".oss-" + cfg.Region + ".aliyuncs.com"
		}
	}
	storage := &ossAssetStorage{client: client, bucket: cfg.Bucket, publicBase: publicBase}
	// Uploads may go over the internal endpoint while downloads must reach the
	// browser, so presigning gets its own public-endpoint client. The SDK uses
	// cfg.Endpoint verbatim when set, so OSS_USE_INTERNAL alone is not enough.
	if publicEndpoint := publicOSSEndpoint(publicBase, cfg.Region); publicEndpoint != "" && publicEndpoint != strings.TrimSuffix(cfg.Endpoint, "/") {
		storage.presignClient = newClient(publicEndpoint)
	}
	assetStorage = storage
	assetPublicBase = publicBase
	return nil
}

// publicOSSEndpoint derives the regional public endpoint ("https://oss-<region>
// .aliyuncs.com") from the bucket's public base URL, so presigned links point at
// a host a browser can reach. Returns "" when the base is not a default OSS
// domain and no region is known (for example a CDN domain).
func publicOSSEndpoint(publicBase, region string) string {
	if parsed, err := url.Parse(publicBase); err == nil && parsed.Host != "" {
		host := parsed.Host
		if idx := strings.Index(host, ".oss-"); idx > 0 {
			return parsed.Scheme + "://" + host[idx+1:]
		}
	}
	if region != "" {
		return "https://oss-" + region + ".aliyuncs.com"
	}
	return ""
}

type ossAssetStorage struct {
	client        *oss.Client
	presignClient *oss.Client
	bucket        string
	publicBase    string
}

// Put streams the body to OSS with a single PutObject call, so a large video
// is never buffered whole in the process.
func (s *ossAssetStorage) Put(ctx context.Context, key string, body io.Reader, size int64, contentType string) error {
	request := &oss.PutObjectRequest{Bucket: oss.Ptr(s.bucket), Key: oss.Ptr(key), Body: body}
	if contentType != "" {
		request.ContentType = oss.Ptr(contentType)
	}
	if size > 0 {
		request.ContentLength = oss.Ptr(size)
	}
	_, err := s.client.PutObject(ctx, request)
	return err
}

func (s *ossAssetStorage) DeletePrefix(ctx context.Context, prefix string) error {
	paginator := s.client.NewListObjectVersionsPaginator(&oss.ListObjectVersionsRequest{
		Bucket: oss.Ptr(s.bucket),
		Prefix: oss.Ptr(prefix),
	})
	for paginator.HasNext() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return fmt.Errorf("list object versions under %s: %w", prefix, err)
		}
		type objectVersion struct{ key, versionID *string }
		versions := make([]objectVersion, 0, len(page.ObjectVersions)+len(page.ObjectDeleteMarkers))
		for _, version := range page.ObjectVersions {
			versions = append(versions, objectVersion{version.Key, version.VersionId})
		}
		for _, marker := range page.ObjectDeleteMarkers {
			versions = append(versions, objectVersion{marker.Key, marker.VersionId})
		}
		for _, version := range versions {
			if version.key == nil || !strings.HasPrefix(*version.key, prefix) {
				continue
			}
			request := &oss.DeleteObjectRequest{Bucket: oss.Ptr(s.bucket), Key: version.key}
			if version.versionID != nil && *version.versionID != "" {
				request.VersionId = version.versionID
			}
			if _, err := s.client.DeleteObject(ctx, request); err != nil {
				return fmt.Errorf("delete %s: %w", *version.key, err)
			}
		}
	}
	return nil
}

func (s *ossAssetStorage) PublicURL(key string) string {
	return s.publicBase + "/" + key
}

// PresignGet signs a GET for the object so download links expire instead of
// exposing a permanent public URL. Presigning uses a client built on the public
// endpoint: the bucket's own endpoint may be the internal one, and a browser
// cannot reach it (and rewriting only the host afterwards would invalidate the
// signature).
func (s *ossAssetStorage) PresignGet(ctx context.Context, key string, expires time.Duration) (string, error) {
	client := s.presignClient
	if client == nil {
		client = s.client
	}
	result, err := client.Presign(ctx, &oss.GetObjectRequest{
		Bucket: oss.Ptr(s.bucket),
		Key:    oss.Ptr(key),
	}, oss.PresignExpires(expires))
	if err != nil {
		return "", fmt.Errorf("presign %s: %w", key, err)
	}
	return result.URL, nil
}

func AssetObjectKey(userID int, logicalID, fileName string) string {
	return fmt.Sprintf("%s%d/%s/%s", assetOSSPrefix, userID, logicalID, sanitizeObjectFileName(fileName))
}

func sanitizeObjectFileName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "_"))
	name = strings.ReplaceAll(name, "/", "_")
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}

// AssetContentType falls back to sniffing the body when the client sends no
// usable Content-Type, because OSS stores the header we upload.
func AssetContentType(declared string, body []byte) string {
	if declared != "" && declared != "application/octet-stream" && strings.Contains(declared, "/") {
		return declared
	}
	if len(body) > 0 {
		return http.DetectContentType(body)
	}
	return "application/octet-stream"
}

// StoreAssetBytes uploads an in-memory payload (a part of a multipart request
// or a downloaded URL body) and returns its public URL.
func StoreAssetBytes(ctx context.Context, userID int, logicalID, fileName, contentType string, data []byte) (string, error) {
	storage := GetAssetStorage()
	if storage == nil {
		return "", ErrAssetStorageDisabled
	}
	key := AssetObjectKey(userID, logicalID, fileName)
	if err := storage.Put(ctx, key, bytes.NewReader(data), int64(len(data)), AssetContentType(contentType, data)); err != nil {
		return "", err
	}
	return storage.PublicURL(key), nil
}

var platformAssetLogicalIDPattern = regexp.MustCompile(`^pa_[0-9a-f]{24}$`)

// assetObjectPrefix is the OSS directory holding exactly one asset. The id is
// validated strictly so a malformed value can never widen a prefix delete to
// another asset or user.
func assetObjectPrefix(userID int, logicalID string) (string, error) {
	if userID <= 0 || !platformAssetLogicalIDPattern.MatchString(logicalID) {
		return "", fmt.Errorf("refusing to build asset prefix for user %d id %q", userID, logicalID)
	}
	return fmt.Sprintf("%s%d/%s/", assetOSSPrefix, userID, logicalID), nil
}

// DeletePlatformAssetFiles permanently removes every stored version of one
// asset from OSS.
func DeletePlatformAssetFiles(ctx context.Context, userID int, logicalID string) error {
	storage := GetAssetStorage()
	if storage == nil {
		return ErrAssetStorageDisabled
	}
	prefix, err := assetObjectPrefix(userID, logicalID)
	if err != nil {
		return err
	}
	return storage.DeletePrefix(ctx, prefix)
}

// assetURLProtection is the SSRF policy for user-supplied asset URLs. It is
// independent of the global relay fetch setting: an operator who disables SSRF
// protection for upstream relays must not thereby let any user make this
// process fetch internal addresses.
func assetURLProtection() (*common.SSRFProtection, error) {
	return common.NewSSRFProtectionFromFetchSetting(
		false, // never allow private/loopback/link-local targets
		false, // domain filter mode off: no whitelist
		false, // IP filter mode off: no per-IP whitelist
		nil,   // domain list unused
		nil,   // ip list unused
		[]string{"80", "443"},
		false, // only validate the literal host here
	)
}

// assetContextDialer opens the TCP connection to an already validated IP:
// a net.Dialer for direct downloads, or a SOCKS5 dialer for juao-proxy.
type assetContextDialer interface {
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
}

// assetURLClient dials the addresses that assetURLProtection approved. The
// hostname is resolved once, every resolved IP is checked, and the connection
// is made to that checked IP, so a second DNS answer cannot swap in an
// internal address between validation and dial.
func assetURLClient(protection *common.SSRFProtection, dialer assetContextDialer) *http.Client {
	transport := &http.Transport{
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        4,
		TLSHandshakeTimeout: 15 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, portText, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			port, err := strconv.Atoi(portText)
			if err != nil {
				return nil, err
			}
			if err := protection.ValidateNetworkTarget(host, port); err != nil {
				return nil, err
			}
			if ip := net.ParseIP(host); ip != nil {
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), portText))
			}
			resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("DNS resolution failed for %s: %v", host, err)
			}
			var lastErr error
			for _, ipAddr := range resolved {
				if ipAddr.IP == nil {
					continue
				}
				if err := protection.ValidateResolvedIP(host, ipAddr.IP); err != nil {
					return nil, err
				}
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), portText))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, fmt.Errorf("DNS resolution for %s returned no usable address", host)
		},
	}
	return &http.Client{
		Transport: transport,
		Timeout:   10 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			return protection.ValidateURL(req.URL.String())
		},
	}
}

// DownloadAssetURL fetches a user-supplied URL with mandatory SSRF filtering,
// refusing bodies larger than the remaining quota.
func DownloadAssetURL(ctx context.Context, rawURL string, maxBytes int64) ([]byte, string, error) {
	protection, err := assetURLProtection()
	if err != nil {
		return nil, "", fmt.Errorf("asset URL policy: %w", err)
	}
	if err := protection.ValidateURL(rawURL); err != nil {
		return nil, "", fmt.Errorf("URL rejected: %v", err)
	}
	limit := min(int64(assetURLDownloadCap), max(0, maxBytes))
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	return downloadWholeAsset(ctx, assetURLClient(protection, dialer), rawURL, limit)
}

// downloadWholeAsset fetches rawURL with one GET, refusing bodies over limit.
// The client is built per download, so its idle connection is closed on
// return instead of leaking.
func downloadWholeAsset(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, string, error) {
	defer client.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
	return readAssetResponse(response, limit)
}

// readAssetResponse reads a whole-body response, refusing bodies over limit.
func readAssetResponse(response *http.Response, limit int64) ([]byte, string, error) {
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, "", fmt.Errorf("source URL returned HTTP %d", response.StatusCode)
	}
	if response.ContentLength > limit && limit > 0 {
		return nil, "", errors.New("source file is larger than the remaining storage quota")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	if limit >= 0 && int64(len(data)) > limit {
		return nil, "", errors.New("source file is larger than the remaining storage quota")
	}
	return data, AssetContentType(response.Header.Get("Content-Type"), data), nil
}

// AssetTypeFromContentType maps a MIME type to the asset library's type names,
// returning "" for types the library does not accept.
func AssetTypeFromContentType(contentType string) string {
	contentType = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch {
	case strings.HasPrefix(contentType, "image/"):
		return "Image"
	case strings.HasPrefix(contentType, "video/"):
		return "Video"
	case strings.HasPrefix(contentType, "audio/"):
		return "Audio"
	default:
		return ""
	}
}

func AssetTypeFromFileName(name string) (string, bool) {
	lowered := strings.ToLower(name)
	switch {
	case hasAnySuffix(lowered, ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".heic", ".heif", ".tiff"):
		return "Image", true
	case hasAnySuffix(lowered, ".mp4", ".mov", ".m4v", ".webm", ".mkv", ".avi", ".flv", ".wmv", ".mpeg", ".mpg"):
		return "Video", true
	case hasAnySuffix(lowered, ".mp3", ".wav", ".m4a", ".aac", ".flac", ".ogg", ".opus", ".wma"):
		return "Audio", true
	default:
		return "", false
	}
}

func hasAnySuffix(value string, suffixes ...string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(value, suffix) {
			return true
		}
	}
	return false
}

// AssetFileNameFromURL derives a storage-safe file name from a source URL.
func AssetFileNameFromURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "file"
	}
	name := sanitizeObjectFileName(parsed.Path[strings.LastIndex(parsed.Path, "/")+1:])
	if name == "file" {
		return "file"
	}
	return name
}
