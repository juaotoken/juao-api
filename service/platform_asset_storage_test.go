package service

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rangeVideoServer serves body with Range support and counts the requests
// carrying a Range header. failRange, when set, makes requests for that exact
// Range header fail with 500.
func rangeVideoServer(t *testing.T, body []byte, honorRange bool, failRange string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var rangeRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			rangeRequests.Add(1)
		}
		if failRange != "" && r.Header.Get("Range") == failRange {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !honorRange {
			r.Header.Del("Range")
		}
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "v.mp4", time.Time{}, bytes.NewReader(body))
	}))
	t.Cleanup(server.Close)
	return server, &rangeRequests
}

func TestDownloadVideoInRangesReassemblesBody(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789abcdef"), 6400) // 102400 bytes
	cases := []struct {
		name          string
		parts         int
		wantRangeReqs int32 // probe + one request per part; 0 for a plain GET
	}{
		{name: "单连接走普通 GET", parts: 1, wantRangeReqs: 0},
		{name: "2 连接", parts: 2, wantRangeReqs: 3},
		{name: "8 连接", parts: 8, wantRangeReqs: 9},
		{name: "16 连接", parts: 16, wantRangeReqs: 17},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, rangeRequests := rangeVideoServer(t, body, true, "")

			data, contentType, err := downloadVideoInRanges(context.Background(), server.Client(), server.URL, int64(len(body)), tc.parts)

			require.NoError(t, err)
			assert.Equal(t, body, data)
			assert.Equal(t, "video/mp4", contentType)
			assert.Equal(t, tc.wantRangeReqs, rangeRequests.Load())
		})
	}
}

func TestDownloadVideoInRangesFallsBackWhenServerIgnoresRange(t *testing.T) {
	body := []byte(strings.Repeat("x", 5000))
	server, _ := rangeVideoServer(t, body, false, "")

	data, _, err := downloadVideoInRanges(context.Background(), server.Client(), server.URL, 10000, 8)

	require.NoError(t, err)
	assert.Equal(t, body, data)
}

func TestDownloadVideoInRangesRejectsBodyOverLimit(t *testing.T) {
	body := []byte(strings.Repeat("x", 5000))
	server, rangeRequests := rangeVideoServer(t, body, true, "")

	_, _, err := downloadVideoInRanges(context.Background(), server.Client(), server.URL, 4999, 4)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "larger than the remaining storage quota")
	assert.Equal(t, int32(1), rangeRequests.Load(), "only the size probe may run")
}

func TestDownloadVideoInRangesFailsWhenAPartFails(t *testing.T) {
	body := []byte(strings.Repeat("x", 4000))
	server, _ := rangeVideoServer(t, body, true, "bytes=1000-1999")

	_, _, err := downloadVideoInRanges(context.Background(), server.Client(), server.URL, 10000, 4)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "HTTP 500")
}

// 号池站上传走内网 OSS 端点，但下载链接必须指向公网端点，否则浏览器打不开。
func TestPublicOSSEndpointDerivesFromBucketURL(t *testing.T) {
	cases := []struct {
		name       string
		publicBase string
		region     string
		want       string
	}{
		{
			name:       "bucket 公网域名",
			publicBase: "https://juao-sucaiku.oss-cn-hangzhou.aliyuncs.com",
			region:     "cn-hangzhou",
			want:       "https://oss-cn-hangzhou.aliyuncs.com",
		},
		{
			name:       "bucket 公网域名带路径",
			publicBase: "https://juao-sucaiku.oss-cn-hangzhou.aliyuncs.com/assets",
			region:     "cn-hangzhou",
			want:       "https://oss-cn-hangzhou.aliyuncs.com",
		},
		{
			name:       "自定义 CDN 域名回退到区域端点",
			publicBase: "https://cdn.example.com",
			region:     "cn-shanghai",
			want:       "https://oss-cn-shanghai.aliyuncs.com",
		},
		{
			name:       "既无 OSS 域名也无 region",
			publicBase: "https://cdn.example.com",
			region:     "",
			want:       "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, publicOSSEndpoint(tc.publicBase, tc.region))
		})
	}
}
