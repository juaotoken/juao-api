package service

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type rangeVideoServer struct {
	*httptest.Server
	rangeRequests atomic.Int32 // requests carrying a Range header
	openConns     atomic.Int32 // client connections not yet closed
}

// newRangeVideoServer serves body with Range support. failRange, when set,
// makes requests for that exact Range header fail with 500.
func newRangeVideoServer(t *testing.T, body []byte, honorRange bool, failRange string) *rangeVideoServer {
	t.Helper()
	server := &rangeVideoServer{}
	rangeRequests := &server.rangeRequests
	server.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			server.openConns.Add(1)
		case http.StateClosed, http.StateHijacked:
			server.openConns.Add(-1)
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	return server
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
			server := newRangeVideoServer(t, body, true, "")

			data, contentType, err := downloadVideoInRanges(context.Background(), server.Client(), server.URL, int64(len(body)), tc.parts)

			require.NoError(t, err)
			assert.Equal(t, body, data)
			assert.Equal(t, "video/mp4", contentType)
			assert.Equal(t, tc.wantRangeReqs, server.rangeRequests.Load())
		})
	}
}

// Each download builds its own client, so connections left idle afterwards
// would never be reused and would leak one socket per archived video.
func TestDownloadVideoInRangesLeavesNoIdleConnections(t *testing.T) {
	body := bytes.Repeat([]byte("v"), 40000)
	for _, parts := range []int{1, 4} {
		server := newRangeVideoServer(t, body, true, "")

		_, _, err := downloadVideoInRanges(context.Background(), server.Client(), server.URL, int64(len(body)), parts)

		require.NoError(t, err)
		require.Eventually(t, func() bool { return server.openConns.Load() == 0 }, 2*time.Second, 10*time.Millisecond,
			"parts=%d: %d connections still open", parts, server.openConns.Load())
	}
}

func TestDownloadVideoInRangesFallsBackWhenServerIgnoresRange(t *testing.T) {
	body := []byte(strings.Repeat("x", 5000))
	server := newRangeVideoServer(t, body, false, "")

	data, _, err := downloadVideoInRanges(context.Background(), server.Client(), server.URL, 10000, 8)

	require.NoError(t, err)
	assert.Equal(t, body, data)
}

func TestDownloadVideoInRangesRejectsBodyOverLimit(t *testing.T) {
	body := []byte(strings.Repeat("x", 5000))
	server := newRangeVideoServer(t, body, true, "")

	_, _, err := downloadVideoInRanges(context.Background(), server.Client(), server.URL, 4999, 4)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "larger than the remaining storage quota")
	assert.Equal(t, int32(1), server.rangeRequests.Load(), "only the size probe may run")
}

func TestDownloadVideoInRangesFailsWhenAPartFails(t *testing.T) {
	body := []byte(strings.Repeat("x", 4000))
	server := newRangeVideoServer(t, body, true, "bytes=1000-1999")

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
