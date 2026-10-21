//go:build integration

package data

import (
	"sync"
	"testing"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestM302PostgresRegistrationTransactionsAndRecovery(t *testing.T) {
	runM302Registration(t, idempotencyPostgres(t), "postgres")
}
func TestM302PostgresConcurrentLastNodeCapacity(t *testing.T) {
	runM302ConcurrentRegistration(t, idempotencyPostgres(t), "postgres")
}

// R-AGENT-02: two first requests cannot consume one intent into different nodes.
func TestM302PostgresConcurrentSameInstallToken(t *testing.T) {
	for _, conflicting := range []bool{false, true} {
		t.Run(map[bool]string{false: "exact-retry", true: "conflicting-identity"}[conflicting], func(t *testing.T) {
			c := idempotencyPostgres(t)
			f := m302Repository(t, c, "postgres")
			first := f.request(t, "C")
			second := proto.Clone(first).(*agentpb.RegisterRequest)
			if conflicting {
				second.RegistrationRequestId = uuid.NewString()
			}
			type outcome struct {
				id  uint64
				err error
			}
			results := make(chan outcome, 2)
			start := make(chan struct{})
			var workers sync.WaitGroup
			for _, request := range []*agentpb.RegisterRequest{first, second} {
				workers.Go(func() {
					<-start
					id, err := f.agents.RegisterAgent(t.Context(), request)
					results <- outcome{id, err}
				})
			}
			close(start)
			workers.Wait()
			close(results)
			successes, conflicts := 0, 0
			var sameID uint64
			for result := range results {
				if result.err != nil {
					require.Equal(t, "AGENT_REGISTRATION_CONFLICT", kerrors.Reason(result.err))
					conflicts++
					continue
				}
				successes++
				require.Positive(t, result.id)
				if sameID != 0 {
					require.Equal(t, sameID, result.id)
				}
				sameID = result.id
			}
			if conflicting {
				require.Equal(t, 1, successes)
				require.Equal(t, 1, conflicts)
			} else {
				require.Equal(t, 2, successes)
				require.Zero(t, conflicts)
			}
			require.Equal(t, 1, c.Node.Query().CountX(t.Context()))
			require.Equal(t, 1, c.NodeAgent.Query().CountX(t.Context()))
			intent := c.InstallToken.Query().OnlyX(t.Context())
			require.NotNil(t, intent.ConsumedAt)
			require.NotNil(t, intent.ConsumedNodeID)
			require.Equal(t, sameID, *intent.ConsumedNodeID)
		})
	}
}
func TestM302PostgresNodeTaskOwnershipAndLeaseFences(t *testing.T) {
	runM302Tasks(t, idempotencyPostgres(t), "postgres")
}
