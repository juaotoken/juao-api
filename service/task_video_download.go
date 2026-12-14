package service

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"golang.org/x/net/proxy"
)

// DownloadTaskVideoURL fetches a finished task video for the asset library.
// With setting.AssetDownloadProxyEnabled it goes through juao-proxy (SOCKS5)
// using setting.AssetProxyDownloadConcurrency parallel ranges; otherwise it
// connects directly with setting.AssetDirectDownloadConcurrency ranges.
//
// Both paths keep the asset SSRF policy: the target host is resolved and
// checked here and the proxy is asked to connect to that checked IP, so the
// proxy can never be pointed at an internal address.
func DownloadTaskVideoURL(ctx context.Context, rawURL string, maxBytes int64) ([]byte, string, error) {
	protection, err := assetURLProtection()
	if err != nil {
		return nil, "", fmt.Errorf("asset URL policy: %w", err)
	}
	if err := protection.ValidateURL(rawURL); err != nil {
		return nil, "", fmt.Errorf("URL rejected: %v", err)
	}
	var dialer assetContextDialer = &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	parts := setting.AssetDirectDownloadConcurrency
	route := "direct"
	if setting.AssetDownloadProxyEnabled {
		proxyAddress := common.GetEnvOrDefaultString("ASSET_DOWNLOAD_PROXY", setting.AssetDownloadProxyAddress)
		socks, err := proxy.SOCKS5("tcp", proxyAddress, nil, dialer.(*net.Dialer))
		if err != nil {
			return nil, "", fmt.Errorf("juao-proxy %s: %w", proxyAddress, err)
		}
		contextDialer, ok := socks.(proxy.ContextDialer)
		if !ok {
			return nil, "", errors.New("SOCKS proxy dialer does not support context cancellation")
		}
		dialer = contextDialer
		parts = setting.AssetProxyDownloadConcurrency
		route = "juao-proxy " + proxyAddress
	}
	parts = min(max(parts, 1), setting.AssetMaxDownloadConcurrency)

	client := assetURLClient(protection, dialer)
	// Parallel ranges only help as separate TCP connections; HTTP/2 would
	// multiplex them onto one.
	transport := client.Transport.(*http.Transport)
	transport.ForceAttemptHTTP2 = false
	transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	transport.MaxIdleConnsPerHost = parts

	limit := min(int64(assetURLDownloadCap), max(0, maxBytes))
	data, contentType, err := downloadVideoInRanges(ctx, client, rawURL, limit, parts)
	if err != nil {
		return nil, "", fmt.Errorf("via %s x%d: %w", route, parts, err)
	}
	return data, contentType, nil
}

// downloadVideoInRanges downloads rawURL using `parts` parallel range
// requests. A one-byte probe learns the size first; a server that ignores
// Range answers the probe with the whole body, which is then used as is.
// With parts <= 1 it is a single plain GET. The client is built per download,
// so its idle connections are closed on return instead of leaking.
func downloadVideoInRanges(ctx context.Context, client *http.Client, rawURL string, limit int64, parts int) ([]byte, string, error) {
	defer client.CloseIdleConnections()
	if parts <= 1 {
		return downloadWholeAsset(ctx, client, rawURL, limit)
	}
	probe, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	probe.Header.Set("Range", "bytes=0-0")
	response, err := client.Do(probe)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusOK {
		return readAssetResponse(response, limit)
	}
	if response.StatusCode != http.StatusPartialContent {
		return nil, "", fmt.Errorf("source URL returned HTTP %d", response.StatusCode)
	}
	_, totalText, _ := strings.Cut(response.Header.Get("Content-Range"), "/")
	total, err := strconv.ParseInt(totalText, 10, 64)
	if err != nil || total <= 0 {
		return nil, "", fmt.Errorf("source URL returned unusable Content-Range %q", response.Header.Get("Content-Range"))
	}
	if total > limit {
		return nil, "", errors.New("source file is larger than the remaining storage quota")
	}
	contentType := response.Header.Get("Content-Type")

	data := make([]byte, total)
	chunk := (total + int64(parts) - 1) / int64(parts)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error
	for start := int64(0); start < total; start += chunk {
		end := min(start+chunk, total) - 1
		wg.Go(func() {
			if err := downloadRangeInto(ctx, client, rawURL, start, data[start:end+1]); err != nil {
				errOnce.Do(func() {
					firstErr = fmt.Errorf("range %d-%d: %w", start, end, err)
					cancel()
				})
			}
		})
	}
	wg.Wait()
	if firstErr != nil {
		return nil, "", firstErr
	}
	return data, AssetContentType(contentType, data), nil
}

// downloadRangeInto fills buf with the bytes starting at offset.
func downloadRangeInto(ctx context.Context, client *http.Client, rawURL string, offset int64, buf []byte) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+int64(len(buf))-1))
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("source URL returned HTTP %d", response.StatusCode)
	}
	if !strings.HasPrefix(response.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", offset)) {
		return fmt.Errorf("unexpected Content-Range %q", response.Header.Get("Content-Range"))
	}
	_, err = io.ReadFull(response.Body, buf)
	return err
}
