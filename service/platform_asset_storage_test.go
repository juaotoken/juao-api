package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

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
