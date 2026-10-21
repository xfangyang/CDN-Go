package client

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/configbundle"
)

// Config validates the received bytes before returning them to the M3-04 atomic apply pipeline.
// It never applies a configuration or reports a success on behalf of a missing renderer.
func (c *Client) Config(ctx context.Context, version uint64, public ed25519.PublicKey) (wire []byte, m configbundle.Metadata, err error) {
	if version == 0 || version > 1<<63-1 {
		return nil, m, configbundle.ErrInvalid
	}
	reply, err := c.Request(ctx, "GET", "/agent/v1/configs/"+strconv.FormatUint(version, 10), "", nil, "")
	if err != nil {
		return nil, m, err
	}
	defer func() {
		err = errors.Join(err, reply.Body.Close())
		if err != nil {
			clear(wire)
			wire = nil
		}
	}()
	if reply.StatusCode != http.StatusOK {
		raw, e := io.ReadAll(io.LimitReader(reply.Body, 4096))
		defer clear(raw)
		if e != nil {
			return nil, m, e
		}
		return nil, m, HTTPFailure(reply.StatusCode, raw)
	}
	if reply.ContentLength <= 0 || reply.ContentLength > configbundle.MaxCompressedBytes || reply.Header.Get("Content-Type") != "application/gzip" || reply.Header.Get("Content-Encoding") != "" {
		return nil, m, configbundle.ErrInvalid
	}
	for _, h := range []string{configbundle.HeaderSHA256, configbundle.HeaderSignature, configbundle.HeaderSchema} {
		if len(reply.Header.Values(h)) != 1 {
			return nil, m, configbundle.ErrInvalid
		}
	}
	schema, e := strconv.ParseUint(reply.Header.Get(configbundle.HeaderSchema), 10, 32)
	if e != nil || schema == 0 || strconv.FormatUint(schema, 10) != reply.Header.Get(configbundle.HeaderSchema) {
		return nil, m, configbundle.ErrInvalid
	}
	m = configbundle.Metadata{NodeID: c.NodeID, Version: version, Schema: uint32(schema), SHA256: reply.Header.Get(configbundle.HeaderSHA256), Size: reply.ContentLength, Signature: reply.Header.Get(configbundle.HeaderSignature)}
	wire, err = io.ReadAll(io.LimitReader(reply.Body, configbundle.MaxCompressedBytes+1))
	if err != nil {
		return nil, m, err
	}
	if err = configbundle.Verify(public, m, wire); err != nil {
		return wire, m, err
	}
	b, e := configbundle.Decode(wire)
	if e != nil || b.Node.ID != strconv.FormatUint(c.NodeID, 10) || b.SchemaVersion != m.Schema {
		return wire, m, configbundle.ErrInvalid
	}
	return wire, m, nil
}
func (c *Client) ConfigResult(ctx context.Context, result *pb.ConfigResultRequest) error {
	if result == nil {
		return fmt.Errorf("AGENT_CONFIG_RESULT_INVALID")
	}
	return c.JSON(ctx, "POST", "/agent/v1/configs/"+strconv.FormatUint(result.Version, 10)+"/result", "", result, nil, "")
}
