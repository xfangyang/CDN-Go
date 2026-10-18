package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/emailverification"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestM202EmailCodeLimitsAndTimes_U026(t *testing.T) {
	for _, scenario := range []string{"correct-fifth", "five-errors-and-resend", "just-before-expiry", "ten-minute-boundary", "cross-purpose-cooldown"} {
		t.Run(scenario, func(t *testing.T) {
			r := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
			ctx := context.Background()
			m202Enable(t, r)
			email := "test-only-limits@example.invalid"
			now := r.Now()
			r.Now = func() time.Time { return now }
			require.NoError(t, r.IssueEmail(ctx, "cdn-user", "REGISTER", email, 0))
			code := m202Code(t, r, email, "REGISTER")
			req := &pb.RegisterCustomerRequest{Username: "test-only-limits", Email: email, Password: m202Encrypted(t, m202Password), Code: code}
			wrong := "000000"
			if code == wrong {
				wrong = "111111"
			}
			switch scenario {
			case "correct-fifth":
				req.Code = wrong
				for range 4 {
					require.Error(t, r.RegisterCustomer(ctx, req))
				}
				req.Code = code
				require.NoError(t, r.RegisterCustomer(ctx, req))
			case "five-errors-and-resend":
				req.Code = wrong
				for range 5 {
					require.Error(t, r.RegisterCustomer(ctx, req))
				}
				req.Code = code
				require.Error(t, r.RegisterCustomer(ctx, req))
				v, err := r.client.EmailVerification.Query().Where(emailverification.EmailEQ(email)).Only(ctx)
				require.NoError(t, err)
				require.Equal(t, int32(5), v.Attempts)
				now = now.Add(time.Minute)
				require.NoError(t, r.IssueEmail(ctx, "cdn-user", "REGISTER", email, 0))
				next := m202Code(t, r, email, "REGISTER")
				require.False(t, next == code)
				require.Error(t, r.RegisterCustomer(ctx, req))
				req.Code = next
				require.NoError(t, r.RegisterCustomer(ctx, req))
			case "ten-minute-boundary":
				now = now.Add(10 * time.Minute)
				require.Error(t, r.RegisterCustomer(ctx, req))
			case "just-before-expiry":
				now = now.Add(10*time.Minute - time.Nanosecond)
				require.NoError(t, r.RegisterCustomer(ctx, req))
			case "cross-purpose-cooldown":
				now = now.Add(time.Minute - time.Nanosecond)
				require.Error(t, r.IssueEmail(ctx, "cdn-user", "RESET_PASSWORD", email, 0))
				now = now.Add(time.Nanosecond)
				require.NoError(t, r.IssueEmail(ctx, "cdn-user", "RESET_PASSWORD", email, 0))
				require.NoError(t, r.RegisterCustomer(ctx, req))
			}
		})
	}
}
