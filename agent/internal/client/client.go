package client

import (
	"bytes"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
)

type Failure struct {
	Status int
	Code   string
}

// ESUnconfigured reports the master answering that no Elasticsearch is configured:
// an expected deployment state for the node, not a fault. / 主控未配置 ES
func ESUnconfigured(err error) bool {
	var f *Failure
	return errors.As(err, &f) && f.Status == http.StatusServiceUnavailable && f.Code == "AGENT_ES_UNCONFIGURED"
}

func (f *Failure) Error() string { return fmt.Sprintf("AGENT_HTTP_%d_%s", f.Status, f.Code) }

type Client struct {
	HTTP       *http.Client
	BaseURL    string
	NodeID     uint64
	Credential []byte
	Now        func() time.Time
}

// Request signs fresh nonces over exact transmitted bytes; secrets never enter URLs. / §10.4。
func (c *Client) Request(ctx context.Context, method, path, query string, body []byte, installToken string, ranges ...string) (*http.Response, error) {
	if !strings.HasPrefix(path, "/agent/v1/") || strings.ContainsAny(path, "?#\r\n") {
		return nil, fmt.Errorf("AGENT_PATH_INVALID")
	}
	u, err := url.Parse(strings.TrimSuffix(c.BaseURL, "/") + path)
	if err != nil {
		return nil, fmt.Errorf("AGENT_URL_INVALID")
	}
	u.RawQuery = query
	request, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if installToken != "" {
		if path != "/agent/v1/register" {
			if !agentproto.ValidToken(installToken) {
				return nil, fmt.Errorf("AGENT_TOKEN_INVALID")
			}
			request.Header.Set("Authorization", "Bearer "+installToken)
		}
	} else {
		nonce, e := agentproto.NewNonce()
		if e != nil {
			return nil, e
		}
		stamp := strconv.FormatInt(c.Now().Unix(), 10)
		signature, e := agentproto.Sign(agentproto.Request{Method: method, Path: u.EscapedPath(), NodeID: c.NodeID, Timestamp: stamp, Nonce: nonce, Body: body}, c.Credential)
		if e != nil {
			return nil, e
		}
		request.Header.Set(agentproto.HeaderNodeID, strconv.FormatUint(c.NodeID, 10))
		request.Header.Set(agentproto.HeaderTimestamp, stamp)
		request.Header.Set(agentproto.HeaderNonce, nonce)
		request.Header.Set(agentproto.HeaderSignature, signature)
	}
	if len(ranges) > 1 {
		return nil, fmt.Errorf("AGENT_RANGE_INVALID")
	}
	if len(ranges) == 1 && ranges[0] != "" {
		request.Header.Set("Range", ranges[0])
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	return c.HTTP.Do(request)
}
func (c *Client) JSON(ctx context.Context, method, path, query string, request, response proto.Message, token string) (err error) {
	var body []byte
	if request != nil {
		body, err = agentproto.Encode(request)
		if err != nil {
			return err
		}
		defer clear(body)
	}
	reply, err := c.Request(ctx, method, path, query, body, token)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, reply.Body.Close()) }()
	raw, err := io.ReadAll(io.LimitReader(reply.Body, agentproto.MaxBodyBytes+1))
	if err != nil {
		return err
	}
	defer clear(raw)
	if len(raw) > agentproto.MaxBodyBytes {
		return fmt.Errorf("AGENT_RESPONSE_TOO_LARGE")
	}
	if reply.StatusCode != http.StatusOK {
		return HTTPFailure(reply.StatusCode, raw)
	}
	if response == nil {
		return nil
	}
	return agentproto.Decode(raw, response)
}
func HTTPFailure(status int, raw []byte) error {
	// Only a bounded stable reason is exposed; a remote error body may contain credentials. / 不回显正文。
	var value struct {
		Reason string `json:"reason"`
	}
	code := "REJECTED"
	if json.Unmarshal(raw, &value) == nil && slices.Contains([]string{
		"AGENT_INVALID_REQUEST", "AGENT_AUTHENTICATION_FAILED", "AGENT_CREDENTIAL_REVOKED", "AGENT_TOKEN_INVALID", "AGENT_NODE_LIMIT", "AGENT_NOT_FOUND", "AGENT_REGISTRATION_CONFLICT", "AGENT_LEASE_LOST", "AGENT_RESULT_CONFLICT", "AGENT_UNAVAILABLE", "AGENT_ES_UNCONFIGURED", "AGENT_ES_KEY_NOT_READY", "AGENT_HTTPS_REQUIRED", "LICENSE_READ_ONLY",
		"NODE_UPGRADE_LEASE_LOST", "NODE_UPGRADE_VERSION_CHANGED", "NODE_UPGRADE_NOT_FOUND",
	}, value.Reason) {
		code = value.Reason
	}

	return &Failure{Status: status, Code: code}
}
func (c *Client) Register(ctx context.Context, r *pb.RegisterRequest) (*pb.RegisterResponse, error) {
	response := new(pb.RegisterResponse)
	err := c.JSON(ctx, "POST", "/agent/v1/register", "", r, response, r.InstallToken)
	return response, err
}
func (c *Client) Heartbeat(ctx context.Context, r *pb.HeartbeatRequest) (*pb.HeartbeatResponse, error) {
	response := new(pb.HeartbeatResponse)
	err := c.JSON(ctx, "POST", "/agent/v1/heartbeat", "", r, response, "")
	return response, err
}
func (c *Client) Usage(ctx context.Context, r *pb.UsageRequest) (*pb.UsageResponse, error) {
	response := new(pb.UsageResponse)
	err := c.JSON(ctx, "POST", "/agent/v1/usage", "", r, response, "")
	return response, err
}

// Events reports the bans the node carried out. / M7-07
func (c *Client) Events(ctx context.Context, r *pb.EventsRequest) (*pb.EventsResponse, error) {
	response := new(pb.EventsResponse)
	err := c.JSON(ctx, "POST", "/agent/v1/events", "", r, response, "")
	return response, err
}
func (c *Client) Poll(ctx context.Context, known uint64) (*pb.PollTasksResponse, error) {
	response := new(pb.PollTasksResponse)
	query := "wait=25&known_version=" + strconv.FormatUint(known, 10)
	err := c.JSON(ctx, "GET", "/agent/v1/tasks", query, nil, response, "")
	return response, err
}
func (c *Client) Result(ctx context.Context, r *pb.TaskResultRequest) error {
	return c.JSON(ctx, "POST", "/agent/v1/tasks/"+strconv.FormatUint(r.Id, 10)+"/result", "", r, nil, "")
}
