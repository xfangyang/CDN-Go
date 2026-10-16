package service

import (
	"testing"

	pb "cdn-go/api/gen/go/license/service/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// M1-07：日志副本脱敏，不影响业务持有的原始凭据。 / Redact logging copies without changing the wire credential.
func TestM107DownloadTokenRedaction(t *testing.T) {
	request := &pb.DownloadTokenRequest{ReleaseId: 1, ActivationCode: "TESTONLYM107DOWNLOAD0001"}
	response := &pb.DownloadTokenResponse{Token: "TEST ONLY download token"}
	requestCopy := proto.Clone(request).(*pb.DownloadTokenRequest)
	requestCopy.Redact()
	responseCopy := proto.Clone(response).(*pb.DownloadTokenResponse)
	responseCopy.Redact()
	require.Empty(t, requestCopy.ActivationCode)
	require.Empty(t, responseCopy.Token)
	require.Equal(t, uint64(1), requestCopy.ReleaseId)
	require.NotEmpty(t, request.ActivationCode)
	require.NotEmpty(t, response.Token)
}
