package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/dnsprovider"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

// Section C / R-ES-UNCONFIGURED: a deployment without Elasticsearch is an explicit,
// stable state — the node endpoint answers 503 AGENT_ES_UNCONFIGURED, not a 500.
func TestSectionCESCredentialUnconfigured(t *testing.T) {
	_, err := (&NodeESKeyRepo{}).Credential(context.Background(), 7)
	require.Error(t, err)
	e := kerrors.FromError(err)
	require.Equal(t, int32(503), e.Code)
	require.Equal(t, "AGENT_ES_UNCONFIGURED", e.Reason)
}

// The statistics projection waits a long time instead of failing noisily every cycle.
func TestSectionCESProjectionUnconfiguredWaits(t *testing.T) {
	reason, delay := esUnconfiguredRetry()
	require.Equal(t, "ES_UNCONFIGURED", reason)
	require.Equal(t, 30*time.Minute, delay)
	repo := &NodeMetricRepo{}
	err := repo.Execute(context.Background(), &biz.TaskJob{})
	require.True(t, errors.Is(err, biz.ErrESUnconfigured))
}

// Section C: provider failures say what happened and what to do, with a 4xx so the
// transport layer does not hide the Chinese message behind "服务内部错误".
func TestSectionCDNSProviderFailureReasons(t *testing.T) {
	cases := []struct {
		kind   dnsprovider.ErrorKind
		code   string
		reason string
		status int32
	}{
		{dnsprovider.Unauthorized, "", "DNS_PROVIDER_REJECTED", 422},
		{dnsprovider.Remote, "", "DNS_PROVIDER_REJECTED", 422},
		{dnsprovider.Precondition, "LINES_UNVERIFIED", "DNS_PROVIDER_LINES_EMPTY", 422},
		{dnsprovider.RateLimited, "", "DNS_PROVIDER_RATE_LIMITED", 429},
		{dnsprovider.Transport, "", "DNS_PROVIDER_UNAVAILABLE", 424},
	}
	for _, c := range cases {
		err := dnsProviderFailure(&dnsprovider.Error{Provider: "aliyun", Operation: "Lines", Kind: c.kind, Code: c.code})
		e := kerrors.FromError(err)
		require.Equal(t, c.reason, e.Reason, string(c.kind))
		require.Equal(t, c.status, e.Code, string(c.kind))
		require.Contains(t, e.Message, "DNS")
	}
	// A non-provider error stays the generic "unavailable" state.
	require.Equal(t, "DNS_PROVIDER_UNAVAILABLE", kerrors.FromError(dnsProviderFailure(errors.New("boom"))).Reason)
}
