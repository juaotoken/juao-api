package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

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
	Delete(ctx context.Context, key string) error
	PublicURL(key string) string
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
	sdkCfg := oss.LoadDefaultConfig().
		WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.AccessKeySecret)).
		WithUseInternalEndpoint(cfg.UseInternal)
	if cfg.Region != "" {
		sdkCfg = sdkCfg.WithRegion(cfg.Region)
	}
	if cfg.Endpoint != "" {
		sdkCfg = sdkCfg.WithEndpoint(cfg.Endpoint)
	}
	client := oss.NewClient(sdkCfg)
	publicBase := strings.TrimSuffix(cfg.PublicBase, "/")
	if publicBase == "" {
		publicBase = "https://" + cfg.Bucket + "." + strings.TrimPrefix(cfg.Endpoint, "https://")
		if cfg.Region != "" && cfg.Endpoint == "" {
			publicBase = "https://" + cfg.Bucket + ".oss-" + cfg.Region + ".aliyuncs.com"
		}
	}
	storage := &ossAssetStorage{client: client, bucket: cfg.Bucket, publicBase: publicBase}
	assetStorage = storage
	assetPublicBase = publicBase
	return nil
}

type ossAssetStorage struct {
	client     *oss.Client
	bucket     string
	publicBase string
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

func (s *ossAssetStorage) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &oss.DeleteObjectRequest{Bucket: oss.Ptr(s.bucket), Key: oss.Ptr(key)})
	return err
}

func (s *ossAssetStorage) PublicURL(key string) string {
	return s.publicBase + "/" + key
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

func DeleteAssetObject(ctx context.Context, objectKey string) error {
	storage := GetAssetStorage()
	if storage == nil {
		return ErrAssetStorageDisabled
	}
	if objectKey == "" {
		return nil
	}
	return storage.Delete(ctx, objectKey)
}

// DownloadAssetURL fetches a user-supplied URL through the SSRF-protected
// client, refusing bodies larger than the storage quota and aborting as soon
// as the download exceeds it.
func DownloadAssetURL(ctx context.Context, rawURL string, maxBytes int64) ([]byte, string, error) {
	if err := ValidateSSRFProtectedFetchURL(rawURL); err != nil {
		return nil, "", fmt.Errorf("request reject: %v", err)
	}
	limit := min(int64(assetURLDownloadCap), max(0, maxBytes))
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	response, err := GetSSRFProtectedHTTPClient().Do(request)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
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
