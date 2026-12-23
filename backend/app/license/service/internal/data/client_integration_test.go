//go:build integration

package data

import (
	"os"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent/activationcode"
	"cdn-go/app/license/service/internal/data/ent/binding"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/licenseproto"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	blog "github.com/tx7do/kratos-bootstrap/logger"
)

func clientRedis(t *testing.T, ctx context.Context) *redis.Client {
	t.Helper()
	if addr := os.Getenv("LOCAL_REDIS"); addr != "" {
		r := redis.NewClient(&redis.Options{Addr: addr, MaxRetries: -1})
		require.NoError(t, r.FlushAll(ctx).Err())
		t.Cleanup(func() { _ = r.Close() })
		return r
	}
	port := network.MustParsePort("6379/tcp")
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{ContainerRequest: testcontainers.ContainerRequest{Image: "redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0", ExposedPorts: []string{"6379/tcp"}, Cmd: []string{"redis-server", "--save", "", "--appendonly", "no"}, HostConfigModifier: func(h *container.HostConfig) {
		h.PortBindings = network.PortMap{port: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
	}, WaitingFor: wait.ForLog("Ready to accept connections")}, Started: true})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, c.Terminate(context.Background())) })
	ports, err := c.Ports(ctx)
	require.NoError(t, err)
	r := redis.NewClient(&redis.Options{Addr: net.JoinHostPort("127.0.0.1", ports[port][0].HostPort), MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, r.Close()) })
	require.NoError(t, r.Ping(ctx).Err())
	return r
}
func testDigest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// M1-03/R-LIC-01/02/03/08/10/U-014：真实事务、Redis 和 HTTPS 模拟主控。
func TestM103ClientPostgresRedisHTTPS(t *testing.T) {
	ctx, db, d := modelDatabase(t)
	applyModels(t, ctx, db)
	seed := seedModels(t, ctx, d.Client)
	redisClient := clientRedis(t, ctx)
	now := time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)
	signingSeed := sha256.Sum256([]byte("TEST ONLY M1-03 integration signing"))
	key := ed25519.NewKeyFromSeed(signingSeed[:])
	pub := key.Public().(ed25519.PublicKey)
	signer := func(g licenseproto.Grant) (licenseproto.SignedGrant, error) { return licenseproto.SignGrant(g, key) }
	repo := NewClientRepo(d)
	client := biz.NewClient(repo, signer, NewNonceRepo(redisClient), func() time.Time { return now })
	serial := 0
	create := func(deployment string) (biz.ActivateInput, uint64) {
		serial++
		l, err := d.Client.License.Create().SetCustomerID(seed.customer).SetTemplateID(seed.template).SetDurationDays(30).SetNodeLimit(5).Save(ctx)
		require.NoError(t, err)
		code := fmt.Sprintf("TESTONLY%016d", serial)
		_, err = d.Client.ActivationCode.Create().SetLicenseID(l.ID).SetPurpose(activationcode.PurposeINITIAL).SetGeneration(1).SetCodeHash(testDigest(code)).SetExpiresAt(now.Add(time.Hour)).Save(ctx)
		require.NoError(t, err)
		credential := sha256.Sum256([]byte("TEST ONLY credential " + code))
		return biz.ActivateInput{Code: code, Deployment: deployment, MachineCode: testDigest("TEST ONLY machine"), Credential: base64.RawURLEncoding.EncodeToString(credential[:]), Version: "test-only", SourceIP: "127.0.0.1"}, l.ID
	}
	dep := func(n int) string { return fmt.Sprintf("12345678-1234-4234-8234-%012d", n) }
	t.Run("exact retry and ciphertext", func(t *testing.T) {
		in, id := create(dep(1))
		first, err := client.Activate(ctx, in)
		require.NoError(t, err)
		again, err := client.Activate(ctx, in)
		require.NoError(t, err)
		require.Equal(t, first, again)
		g, err := licenseproto.VerifyGrant(first, pub)
		require.NoError(t, err)
		require.Equal(t, id, g.LicenseID)
		b, err := repo.FindBinding(ctx, in.Deployment)
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(b.Ciphertext, "enc:v1:"))
		require.NotContains(t, b.Ciphertext, in.Credential)
		a, err := d.Client.ActivationCode.Query().Where(activationcode.LicenseIDEQ(id)).Only(ctx)
		require.NoError(t, err)
		require.NotNil(t, a.ConsumedAt)
		require.NotContains(t, string(a.ActivationResult), in.Code)
		require.NotContains(t, string(a.ActivationResult), in.Credential)
		in.Credential = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))
		_, err = client.Activate(ctx, in)
		require.Equal(t, "ACTIVATION_CODE_INVALID", kerrors.FromError(err).Reason)
	})
	t.Run("same code concurrent deployments", func(t *testing.T) {
		in, id := create(dep(2))
		start := make(chan struct{})
		results := make(chan error, 2)
		var wg sync.WaitGroup
		for i := range 2 {
			wg.Go(func() {
				attempt := in
				attempt.Deployment = dep(20 + i)
				<-start
				_, err := client.Activate(ctx, attempt)
				results <- err
			})
		}
		close(start)
		wg.Wait()
		close(results)
		success := 0
		for err := range results {
			if err == nil {
				success++
			}
		}
		require.Equal(t, 1, success)
		count, err := d.Client.Binding.Query().Where(binding.LicenseIDEQ(id)).Count(ctx)
		require.NoError(t, err)
		require.Equal(t, 1, count)
	})
	t.Run("same deployment competing licenses", func(t *testing.T) {
		one, id1 := create(dep(3))
		two, id2 := create(dep(3))
		start := make(chan struct{})
		results := make(chan error, 2)
		var wg sync.WaitGroup
		for _, in := range []biz.ActivateInput{one, two} {
			wg.Go(func() { <-start; _, err := client.Activate(ctx, in); results <- err })
		}
		close(start)
		wg.Wait()
		close(results)
		success := 0
		for err := range results {
			if err == nil {
				success++
			} else {
				require.Equal(t, "BINDING_CONFLICT", kerrors.FromError(err).Reason)
			}
		}
		require.Equal(t, 1, success)
		active := 0
		for _, id := range []uint64{id1, id2} {
			l, err := d.Client.License.Get(ctx, id)
			require.NoError(t, err)
			if l.ValidFrom != nil {
				active++
			} else {
				a, err := d.Client.ActivationCode.Query().Where(activationcode.LicenseIDEQ(id)).Only(ctx)
				require.NoError(t, err)
				require.Nil(t, a.ConsumedAt)
			}
		}
		require.Equal(t, 1, active)
	})
	t.Run("sign failure rolls back", func(t *testing.T) {
		in, id := create(dep(4))
		broken := biz.NewClient(repo, func(licenseproto.Grant) (licenseproto.SignedGrant, error) {
			return licenseproto.SignedGrant{}, fmt.Errorf("test-only-signer-unavailable")
		}, NewNonceRepo(redisClient), func() time.Time { return now })
		_, err := broken.Activate(ctx, in)
		require.Error(t, err)
		l, err := d.Client.License.Get(ctx, id)
		require.NoError(t, err)
		require.Nil(t, l.ValidFrom)
		b, err := repo.FindBinding(ctx, in.Deployment)
		require.NoError(t, err)
		require.Nil(t, b)
		_, err = client.Activate(ctx, in)
		require.NoError(t, err)
	})
	t.Run("cancellation rolls back", func(t *testing.T) {
		in, id := create(dep(5))
		cancelCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		broken := biz.NewClient(repo, func(g licenseproto.Grant) (licenseproto.SignedGrant, error) { cancel(); return signer(g) }, NewNonceRepo(redisClient), func() time.Time { return now })
		_, err := broken.Activate(cancelCtx, in)
		require.Error(t, err)
		l, err := d.Client.License.Get(ctx, id)
		require.NoError(t, err)
		require.Nil(t, l.ValidFrom)
	})

	in, id := create(dep(6))
	cfg := &conf.Bootstrap{Server: &conf.Server{Rest: &conf.Server_REST{Network: "tcp", Addr: "127.0.0.1:0"}}}
	appctx := bootstrap.NewContextWithParam(ctx, nil, cfg, blog.NopLogger())
	svc := service.NewClientService(client, func(err error) { t.Logf("expected internal error category: %T", err) })
	rest, err := server.NewRestServer(appctx, service.NewHealthService(), fstest.MapFS{"web/license/index.html": {Data: []byte("test-only portal")}}, server.ClientOptions{Service: svc})
	require.NoError(t, err)
	httpServer := httptest.NewServer(rest)
	defer httpServer.Close()
	tlsServer := httptest.NewTLSServer(rest)
	defer tlsServer.Close()
	send := func(target *httptest.Server, path string, body []byte, headers map[string]string) (int, []byte) {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, "POST", target.URL+path, bytes.NewReader(body))
		require.NoError(t, err)
		request.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			request.Header.Set(k, v)
		}
		response, err := target.Client().Do(request)
		require.NoError(t, err)
		defer func() { require.NoError(t, response.Body.Close()) }()
		raw, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, "no-store", response.Header.Get("Cache-Control"))
		return response.StatusCode, raw
	}
	activationBody, err := json.Marshal(map[string]any{"activationCode": in.Code, "deploymentId": in.Deployment, "machineCode": in.MachineCode, "instanceCredential": in.Credential, "masterVersion": in.Version})
	require.NoError(t, err)
	t.Run("HTTP and forged TLS denied", func(t *testing.T) {
		status, raw := send(httpServer, "/license/client/v1/activate", activationBody, map[string]string{"X-Forwarded-Proto": "https"})
		require.Equal(t, 403, status)
		require.Contains(t, string(raw), "HTTPS_REQUIRED")
	})
	t.Run("real HTTPS activation ignores spoofed IP", func(t *testing.T) {
		status, raw := send(tlsServer, "/license/client/v1/activate", activationBody, map[string]string{"X-Forwarded-For": "192.0.2.99", "X-Real-IP": "192.0.2.98"})
		require.Equal(t, 200, status, string(raw))
		signed, err := licenseproto.DecodeSignedGrant(raw)
		require.NoError(t, err)
		g, err := licenseproto.VerifyGrant(signed, pub)
		require.NoError(t, err)
		require.Equal(t, "127.0.0.1", g.BoundIP)
	})
	bindingState, err := repo.FindBinding(ctx, in.Deployment)
	require.NoError(t, err)
	keyBytes, err := base64.RawURLEncoding.DecodeString(in.Credential)
	require.NoError(t, err)
	nonceIndex := 0
	sign := func(body []byte, stamp time.Time) map[string]string {
		nonceIndex++
		r := licenseproto.RequestSignature{Method: "POST", Path: "/license/client/v1/check", Deployment: in.Deployment, Timestamp: strconv.FormatInt(stamp.Unix(), 10), Nonce: fmt.Sprintf("%032x", nonceIndex), Body: body}
		signature, err := licenseproto.SignRequest(r, keyBytes)
		require.NoError(t, err)
		return map[string]string{licenseproto.HeaderDeployment: in.Deployment, licenseproto.HeaderTimestamp: r.Timestamp, licenseproto.HeaderNonce: r.Nonce, licenseproto.HeaderSignature: signature}
	}
	body := func(generation uint64) []byte {
		raw, err := json.Marshal(map[string]any{"bindingGeneration": strconv.FormatUint(generation, 10), "machineCode": in.MachineCode, "nodeCount": "2", "siteCount": "9007199254740993", "masterVersion": "test-only"})
		require.NoError(t, err)
		return raw
	}
	t.Run("real Redis replay and timestamp boundaries", func(t *testing.T) {
		payload := body(1)
		headers := sign(payload, now)
		status, raw := send(tlsServer, "/license/client/v1/check", payload, headers)
		require.Equal(t, 200, status, string(raw))
		status, raw = send(tlsServer, "/license/client/v1/check", payload, headers)
		require.Equal(t, 401, status)
		require.Contains(t, string(raw), "LICENSE_NONCE_REPLAY")
		ttl, err := redisClient.TTL(ctx, "cdn-license:client:nonce:v1:"+in.Deployment+":"+headers[licenseproto.HeaderNonce]).Result()
		require.NoError(t, err)
		require.InDelta(t, 600, ttl.Seconds(), 2)
		for _, seconds := range []int{-301, -300, 300, 301} {
			headers := sign(payload, now.Add(time.Duration(seconds)*time.Second))
			status, raw := send(tlsServer, "/license/client/v1/check", payload, headers)
			if seconds == -301 || seconds == 301 {
				require.Equal(t, 401, status)
				require.Contains(t, string(raw), "LICENSE_TIMESTAMP_INVALID")
			} else {
				require.Equal(t, 200, status, string(raw))
			}
		}
	})
	t.Run("single and multi-generation catch-up", func(t *testing.T) {
		require.NoError(t, d.Client.Binding.UpdateOneID(bindingState.ID).SetGeneration(3).Exec(ctx))
		require.NoError(t, d.Client.License.UpdateOneID(id).SetBindingGeneration(3).Exec(ctx))
		for _, generation := range []uint64{2, 1, 3, 0, 4} {
			payload := body(generation)
			status, raw := send(tlsServer, "/license/client/v1/check", payload, sign(payload, now))
			if generation == 0 || generation > 3 {
				require.Equal(t, 409, status)
				require.Contains(t, string(raw), "BINDING_GENERATION_MISMATCH")
			} else {
				require.Equal(t, 200, status, string(raw))
				signed, err := licenseproto.DecodeSignedGrant(raw)
				require.NoError(t, err)
				grant, err := licenseproto.VerifyGrant(signed, pub)
				require.NoError(t, err)
				require.Equal(t, uint64(3), grant.BindingGeneration)
			}
		}
	})
	t.Run("bad HMAC precedes JSON parsing", func(t *testing.T) {
		payload := []byte("not json")
		headers := sign(payload, now)
		headers[licenseproto.HeaderSignature] = strings.Repeat("0", 64)
		status, raw := send(tlsServer, "/license/client/v1/check", payload, headers)
		require.Equal(t, 401, status)
		require.Contains(t, string(raw), "LICENSE_SIGNATURE_INVALID")
	})
	t.Run("released credentials cannot authenticate or use old auth", func(t *testing.T) {
		payload := body(1)
		headers := sign(payload, now)
		request := licenseproto.RequestSignature{Method: "POST", Path: "/license/client/v1/check", Deployment: in.Deployment, Timestamp: headers[licenseproto.HeaderTimestamp], Nonce: headers[licenseproto.HeaderNonce], Signature: headers[licenseproto.HeaderSignature], Body: payload}
		auth, err := client.Authenticate(ctx, request)
		require.NoError(t, err)
		require.NoError(t, d.Client.Binding.UpdateOneID(bindingState.ID).SetReleasedAt(now).ClearCredentialCiphertext().Exec(ctx))
		_, err = client.Check(ctx, biz.CheckInput{Authentication: auth, Generation: 1, MachineCode: in.MachineCode, SourceIP: in.SourceIP, Version: in.Version})
		require.Equal(t, "BINDING_NOT_FOUND", kerrors.FromError(err).Reason)
		status, raw := send(tlsServer, "/license/client/v1/check", payload, sign(payload, now))
		require.Equal(t, 401, status)
		require.Contains(t, string(raw), "BINDING_NOT_FOUND")
		// U-014：重绑后同 deployment 的新绑定也不接受旧凭据或旧认证上下文。
		rebind := in
		rebind.Code = "TESTONLYREBIND" + strings.Repeat("0", 10)
		rebind.Credential = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
		_, err = d.Client.ActivationCode.Create().SetLicenseID(id).SetPurpose(activationcode.PurposeREBIND).SetGeneration(4).SetCodeHash(testDigest(rebind.Code)).SetExpiresAt(now.Add(time.Hour)).Save(ctx)
		require.NoError(t, err)
		_, err = client.Activate(ctx, rebind)
		require.NoError(t, err)
		status, raw = send(tlsServer, "/license/client/v1/check", payload, sign(payload, now))
		require.Equal(t, 401, status)
		require.Contains(t, string(raw), "LICENSE_SIGNATURE_INVALID")
		_, err = client.Check(ctx, biz.CheckInput{Authentication: auth, Generation: 1, MachineCode: in.MachineCode, SourceIP: in.SourceIP, Version: in.Version})
		require.Equal(t, "BINDING_NOT_FOUND", kerrors.FromError(err).Reason)
		keyBytes, err = base64.RawURLEncoding.DecodeString(rebind.Credential)
		require.NoError(t, err)
		status, raw = send(tlsServer, "/license/client/v1/check", body(4), sign(body(4), now))
		require.Equal(t, 200, status, string(raw))
		// Redis 命令被拒时不能跳过 nonce 检查。 / A real Redis ACL failure must fail closed.
		require.NoError(t, redisClient.Do(ctx, "ACL", "SETUSER", "default", "-set").Err())
		status, raw = send(tlsServer, "/license/client/v1/check", body(4), sign(body(4), now))
		require.Equal(t, 503, status)
		require.Contains(t, string(raw), "UNAVAILABLE")
		require.NoError(t, redisClient.Do(ctx, "ACL", "SETUSER", "default", "+set").Err())
	})
}
