package biz

import (
	"testing"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

// §9.15 / R-STREAM-01: "88 88/tcp 99/udp"; a bare port uses the default
// protocol; (protocol, port) may appear once per rule.
func TestRSTREAM01ParseStreamListens(t *testing.T) {
	got, err := ParseStreamListens("99/UDP 88  100", "TCP")
	require.NoError(t, err)
	require.Equal(t, []StreamListen{{88, "TCP"}, {99, "UDP"}, {100, "TCP"}}, got)
	require.Equal(t, "88/tcp 99/udp 100/tcp", FormatStreamListens(got))
	got, err = ParseStreamListens("88 88/tcp", "UDP")
	require.NoError(t, err)
	require.Equal(t, []StreamListen{{88, "TCP"}, {88, "UDP"}}, got)
	for _, bad := range []string{"", "88 88/tcp", "0", "65536", "088", "88/sctp", "a"} {
		_, err = ParseStreamListens(bad, "TCP")
		require.Equal(t, "STREAM_INVALID_LISTEN", kerrors.Reason(err), bad)
	}
}

func TestRSTREAMNormalizeOriginsAndACL(t *testing.T) {
	origins, err := NormalizeStreamOrigins([]StreamOrigin{{IP: " 192.0.2.1 ", Port: 80}})
	require.NoError(t, err)
	require.Equal(t, []StreamOrigin{{IP: "192.0.2.1", Port: 80, Weight: 1}}, origins)
	for _, bad := range [][]StreamOrigin{nil, {{IP: "example.com", Port: 80}}, {{IP: "127.0.0.1", Port: 80}},
		{{IP: "2001:db8::1", Port: 80}}, {{IP: "192.0.2.1", Port: 0}}, {{IP: "192.0.2.1", Port: 80, Weight: 101}},
		{{IP: "192.0.2.1", Port: 80}, {IP: "192.0.2.1", Port: 80}}} {
		_, err = NormalizeStreamOrigins(bad)
		require.Equal(t, "STREAM_INVALID_ORIGIN", kerrors.Reason(err))
	}
	acl, err := NormalizeStreamACL([]StreamACLRule{{CIDR: "198.51.100.7/24", Action: "DENY"}, {CIDR: "203.0.113.9", Action: "ALLOW"}}, 2)
	require.NoError(t, err)
	require.Equal(t, []StreamACLRule{{CIDR: "198.51.100.0/24", Action: "DENY"}, {CIDR: "203.0.113.9", Action: "ALLOW"}}, acl)
	_, err = NormalizeStreamACL([]StreamACLRule{{CIDR: "1.1.1.1", Action: "ALLOW"}}, 0)
	require.Error(t, err, "the resource cap applies")
	_, err = NormalizeStreamACL([]StreamACLRule{{CIDR: "1.1.1.1", Action: "LOG"}}, 5)
	require.Error(t, err)
}

// §9.15 批量添加: "监听端口|IP|回源端口".
func TestRSTREAMParseBatch(t *testing.T) {
	lines, err := ParseStreamBatch("88/tcp 99/udp|1.2.3.4|8080\n\n# x\n88|1.2.3.4\n77|1.2.3.4,5.6.7.8|0")
	require.NoError(t, err)
	require.Len(t, lines, 3)
	require.Equal(t, StreamBatchLine{Line: 1, Listen: "88/tcp 99/udp", IPs: []string{"1.2.3.4"}, Port: 8080}, lines[0])
	require.Error(t, lines[1].Err)
	require.Equal(t, uint32(5), lines[2].Line)
	require.Error(t, lines[2].Err)
	_, err = ParseStreamBatch(" \n#")
	require.Error(t, err)
}

// R-STREAM-02: 0 means unlimited.
func TestRSTREAM02PortsOver(t *testing.T) {
	require.False(t, StreamPortsOver(1000, 0))
	require.False(t, StreamPortsOver(3, 3))
	require.True(t, StreamPortsOver(4, 3))
}
