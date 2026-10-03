package oss

// 本文件针对 utils.go 的 URL 拼接函数做表驱动测试：
//   - JoinObjectUrl：endpoint/bucket/object 各自规范化斜杠后拼接；
//   - ReplaceEndpointHost：URL 中的 endpoint 子串替换，空入参直通；

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestJoinObjectUrl 表驱动校验 URL 拼接的斜杠规范化。
func TestJoinObjectUrl(t *testing.T) {
	tests := []struct {
		name       string
		endpoint   string
		bucketName string
		objectName string
		want       string
	}{
		{"trailing and leading slashes trimmed", "http://h/", "/b/", "/o.png", "http://h/b/o.png"},
		{"clean parts unchanged", "http://h", "b", "o.png", "http://h/b/o.png"},
		{"object leading slashes all trimmed", "http://h", "b", "///x.png", "http://h/b/x.png"},
		{"all empty yields bare slashes", "", "", "", "//"},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, JoinObjectUrl(tt.endpoint, tt.bucketName, tt.objectName),
				"JoinObjectUrl(%q,%q,%q)", tt.endpoint, tt.bucketName, tt.objectName)
		})
	}
}

// TestReplaceEndpointHost 表驱动校验 endpoint 子串替换与空入参直通。
func TestReplaceEndpointHost(t *testing.T) {
	tests := []struct {
		name     string
		rawURL   string
		host     string
		endpoint string
		want     string
	}{
		{"empty url passthrough", "", "h", "e", ""},
		{"empty host passthrough", "u", "", "e", "u"},
		{"endpoint replaced by host", "http://minio:9000/a/b", "http://cdn.example", "http://minio:9000", "http://cdn.example/a/b"},
		{"no occurrence unchanged", "http://other/x", "http://cdn", "http://no-such-endpoint-host", "http://other/x"},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, ReplaceEndpointHost(tt.rawURL, tt.host, tt.endpoint),
				"ReplaceEndpointHost(%q,%q,%q)", tt.rawURL, tt.host, tt.endpoint)
		})
	}
}
