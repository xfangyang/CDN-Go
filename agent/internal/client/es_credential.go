package client

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
)

// ESCredential uses the registered HMAC identity; it cannot choose a different
// node or invoke the master's ES security endpoint. / M3-07。
func (c *Client) ESCredential(ctx context.Context) (*pb.ESCredentialResponse, error) {
	response := new(pb.ESCredentialResponse)
	e := c.JSON(ctx, "POST", "/agent/v1/es-credential", "", &pb.ESCredentialRequest{}, response, "")
	return response, e
}
