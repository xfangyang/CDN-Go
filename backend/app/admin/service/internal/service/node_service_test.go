package service

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"testing"
)

// M3-01 / U-038: log redaction must not alter the single wire response.
func TestM301InstallTokenResponseRedactsLoggingCopy(t *testing.T) {
	response := &pb.IssueInstallTokenResponse{Token: "TEST ONLY M3-01 plaintext token", Data: &pb.InstallToken{Id: 9007199254740993}}
	clone := proto.Clone(response).(*pb.IssueInstallTokenResponse)
	clone.Redact()
	require.Empty(t, clone.Token)
	require.NotEmpty(t, response.Token)
	require.Equal(t, uint64(9007199254740993), clone.Data.Id)
}
