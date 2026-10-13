package server

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// R-LIC-10：发布构建不可通过环境开关开启明文 HTTP。 / Production wins over development flags.
func TestM103HTTPSBuildPolicy(t *testing.T) {
	for _, mode := range []string{"", "production", "development"} {
		for _, flag := range []string{"", "false", "true"} {
			t.Setenv("CDN_LICENSE_ENV", mode)
			t.Setenv("CDN_LICENSE_ALLOW_INSECURE_HTTP", flag)
			require.Equal(t, developmentBuild && mode == "development" && flag == "true", insecureClientHTTP())
		}
	}
}

// R-LIC-01：只信任显式代理段，沿连接向左解析，客户端填入的更左地址不能冒充来源。
func TestM103SourceIPTrustBoundary(t *testing.T) {
	policy, err := NewSourceIPPolicy([]string{"127.0.0.0/8", "10.0.0.0/8"})
	require.NoError(t, err)
	for _, tc := range []struct {
		peer, forward, want string
		fail                bool
	}{
		{"192.0.2.1:1234", "203.0.113.99", "192.0.2.1", false},
		{"127.0.0.1:1234", "203.0.113.99, 192.0.2.1, 10.0.0.2", "192.0.2.1", false},
		{"127.0.0.1:1234", "192.0.2.1", "192.0.2.1", false},
		{"127.0.0.1:1234", "bad", "", true},
		{"bad", "", "", true},
	} {
		request := httptest.NewRequest("POST", "https://example.invalid/license/client/v1/check", nil)
		request.RemoteAddr = tc.peer
		request.Header.Set("X-Forwarded-For", tc.forward)
		got, err := policy.Resolve(request)
		if tc.fail {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		}
	}
	_, err = NewSourceIPPolicy([]string{"not-a-CIDR"})
	require.Error(t, err)
	request := httptest.NewRequest("POST", "https://example.invalid/", nil)
	request.RemoteAddr = "127.0.0.1:1234"
	request.Header.Add("X-Forwarded-For", "192.0.2.1")
	request.Header.Add("X-Forwarded-For", "192.0.2.2")
	_, err = policy.Resolve(request)
	require.Error(t, err)
}
