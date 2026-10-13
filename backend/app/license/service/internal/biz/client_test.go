package biz

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"cdn-go/pkg/licenseproto"
	"github.com/stretchr/testify/require"
)

type testSecrets struct{}

func (testSecrets) Encrypt(_ SecretRef, b []byte) (string, error) {
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func (testSecrets) Decrypt(_ SecretRef, s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(s)
}

type testNonces map[string]bool

func (n testNonces) Claim(_ context.Context, dep, nonce string, _ time.Duration) (bool, error) {
	key := dep + nonce
	if n[key] {
		return false, nil
	}
	n[key] = true
	return true, nil
}

type testRepository struct {
	l        LicenseState
	a        ActivationState
	b        *BindingState
	events   []CheckEvent
	fail     string
	codeHash string
}

func (r *testRepository) Secrets() SecretStore { return testSecrets{} }
func (r *testRepository) ActivationLicense(_ context.Context, hash string) (uint64, error) {
	if hash != r.codeHash {
		return 0, ClientError("ACTIVATION_CODE_INVALID")
	}
	return r.l.ID, nil
}
func (r *testRepository) FindBinding(_ context.Context, dep string) (*BindingState, error) {
	if r.b == nil || r.b.Released || r.b.Deployment != dep {
		return nil, nil
	}
	b := *r.b
	return &b, nil
}
func (r *testRepository) Transaction(ctx context.Context, _ uint64, fn func(ClientTx) error) error {
	copyRepo := *r
	if r.b != nil {
		b := *r.b
		copyRepo.b = &b
	}
	if err := fn(&copyRepo); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	*r = copyRepo
	return nil
}
func (r *testRepository) License() *LicenseState { return &r.l }
func (r *testRepository) Code(_ context.Context, _ string) (*ActivationState, error) {
	a := r.a
	return &a, nil
}
func (r *testRepository) Binding(ctx context.Context, dep string) (*BindingState, error) {
	return r.FindBinding(ctx, dep)
}
func (r *testRepository) SaveLicense(_ context.Context, l *LicenseState) error { r.l = *l; return nil }
func (r *testRepository) CreateBinding(_ context.Context, b *BindingState, key []byte) error {
	if r.fail == "create" {
		return errors.New("test-only-create-failure")
	}
	if r.b != nil && !r.b.Released {
		return ClientError("BINDING_CONFLICT")
	}
	b.ID = 1
	b.Ciphertext, _ = (testSecrets{}).Encrypt(SecretRef{}, key)
	r.b = b
	return nil
}
func (r *testRepository) SaveBinding(_ context.Context, b *BindingState, _ time.Time) error {
	r.b = b
	return nil
}
func (r *testRepository) ConsumeCode(_ context.Context, a *ActivationState, _ time.Time) error {
	if r.fail == "consume" {
		return errors.New("test-only-consume-failure")
	}
	a.Consumed = true
	r.a = *a
	return nil
}
func (r *testRepository) RecordCheck(_ context.Context, e CheckEvent) error {
	if r.fail == "event" {
		return errors.New("test-only-event-failure")
	}
	r.events = append(r.events, e)
	return nil
}
func unitClient(t *testing.T) (*Client, *testRepository, ActivateInput, ed25519.PublicKey) {
	t.Helper()
	now := time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)
	code := "TESTONLY" + strings.Repeat("A", 16)
	r := &testRepository{l: LicenseState{ID: 1, CustomerName: "test-only", Status: "ACTIVE", DurationDays: 30, NodeLimit: 5, GraceDays: 7, LeaseHours: 72}, a: ActivationState{ID: 1, LicenseID: 1, Generation: 1, Purpose: "INITIAL", ExpiresAt: now.Add(time.Hour)}, codeHash: digest([]byte(code))}
	seed := sha256.Sum256([]byte("TEST ONLY M1-03 signing key"))
	key := ed25519.NewKeyFromSeed(seed[:])
	c := NewClient(r, func(g licenseproto.Grant) (licenseproto.SignedGrant, error) { return licenseproto.SignGrant(g, key) }, testNonces{}, func() time.Time { return now })
	credential := sha256.Sum256([]byte("TEST ONLY M1-03 instance key"))
	in := ActivateInput{Code: code, Deployment: "12345678-1234-4234-8234-123456789abc", MachineCode: digest([]byte("TEST ONLY machine")), Version: "test-only", Credential: base64.RawURLEncoding.EncodeToString(credential[:]), SourceIP: "192.0.2.1"}
	return c, r, in, key.Public().(ed25519.PublicKey)
}
func activated(t *testing.T) (*Client, *testRepository, ActivateInput, CheckInput) {
	t.Helper()
	c, r, in, _ := unitClient(t)
	_, err := c.Activate(t.Context(), in)
	require.NoError(t, err)
	return c, r, in, CheckInput{Authentication: Authentication{BindingID: r.b.ID, LicenseID: r.l.ID, Deployment: in.Deployment, CredentialHash: r.b.CredentialHash}, Generation: 1, MachineCode: in.MachineCode, Version: in.Version, SourceIP: in.SourceIP}
}

// R-LIC-01/02/03/08, U-008：首次起算、精确恢复、异元组拒绝、签名失败回滚。
func TestM103ActivationAndExactRecovery(t *testing.T) {
	c, r, in, pub := unitClient(t)
	result, err := c.Activate(t.Context(), in)
	require.NoError(t, err)
	g, err := licenseproto.VerifyGrant(result, pub)
	require.NoError(t, err)
	require.Equal(t, "2026-11-12T00:00:00Z", g.ExpiresAt)
	require.Equal(t, "2026-10-16T00:00:00Z", g.OfflineLeaseUntil)
	repeat, err := c.Activate(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, result, repeat)
	require.Equal(t, uint64(1), r.l.Generation)
	for name, change := range map[string]func(*ActivateInput){"deployment": func(i *ActivateInput) { i.Deployment = "22345678-1234-4234-8234-123456789abc" }, "credential": func(i *ActivateInput) {
		i.Credential = base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("b", 32)))
	}, "source": func(i *ActivateInput) { i.SourceIP = "192.0.2.2" }, "machine": func(i *ActivateInput) { i.MachineCode = strings.Repeat("b", 64) }} {
		t.Run(name, func(t *testing.T) {
			other := in
			change(&other)
			_, err := c.Activate(t.Context(), other)
			require.Error(t, err)
		})
	}
	r.l.Status = "SUSPENDED"
	_, err = c.Activate(t.Context(), in)
	require.Equal(t, "SUSPENDED", reason(err))
	for _, fail := range []string{"create", "consume", "sign"} {
		t.Run(fail, func(t *testing.T) {
			c, r, in, _ := unitClient(t)
			r.fail = fail
			if fail == "sign" {
				c.signer = func(licenseproto.Grant) (licenseproto.SignedGrant, error) {
					return licenseproto.SignedGrant{}, errors.New("test-only-sign-failure")
				}
			}
			_, err := c.Activate(t.Context(), in)
			require.Error(t, err)
			require.Nil(t, r.b)
			require.Nil(t, r.l.ValidFrom)
			require.False(t, r.a.Consumed)
		})
	}
}

// U-014：允许单代和跨多代，未来代次和解绑后的旧认证均不能成功。
func TestM103U014GenerationAndRevocation(t *testing.T) {
	for _, request := range []uint64{1, 2, 3, 0, 4} {
		t.Run(fmt.Sprint(request), func(t *testing.T) {
			c, r, _, in := activated(t)
			r.b.Generation = 3
			r.l.Generation = 3
			in.Generation = request
			result, err := c.Check(t.Context(), in)
			if request == 0 || request > 3 {
				require.Equal(t, "BINDING_GENERATION_MISMATCH", reason(err))
				return
			}
			require.NoError(t, err)
			g, err := licenseproto.DecodeGrant(result.Grant)
			require.NoError(t, err)
			require.Equal(t, uint64(3), g.BindingGeneration)
			require.Equal(t, uint64(3), r.b.Generation)
		})
	}
	c, r, _, in := activated(t)
	r.b.Released = true
	_, err := c.Check(t.Context(), in)
	require.Equal(t, "BINDING_NOT_FOUND", reason(err))
	r.b.Released = false
	r.b.ID = 2
	r.b.CredentialHash = "test-only-new-hash"
	_, err = c.Check(t.Context(), in)
	require.Equal(t, "BINDING_NOT_FOUND", reason(err))
}

// R-LIC-03/04, U-009：当前 IP/机器码先于期限判断；宽限续租和清空机器码恢复。
func TestM103CheckStatusGraceAndPendingChanges(t *testing.T) {
	for _, status := range []string{"SUSPENDED", "REVOKED", "ACTIVE"} {
		t.Run(status, func(t *testing.T) {
			c, r, _, in := activated(t)
			r.l.Status = status
			past := c.now().Add(-time.Hour)
			r.l.ExpiresAt = &past
			start := past.AddDate(0, 0, -30)
			r.l.ValidFrom = &start
			result, err := c.Check(t.Context(), in)
			if status != "ACTIVE" {
				require.Equal(t, status, reason(err))
			} else {
				require.NoError(t, err)
				g, err := licenseproto.DecodeGrant(result.Grant)
				require.NoError(t, err)
				require.Equal(t, past.Format(time.RFC3339), g.ExpiresAt)
			}
		})
	}
	c, r, _, in := activated(t)
	r.b.PendingIP = "192.0.2.2"
	_, err := c.Check(t.Context(), in)
	require.Equal(t, "IP_MISMATCH", reason(err))
	require.Equal(t, "192.0.2.1", r.b.IP)
	in.SourceIP = "192.0.2.2"
	in.MachineCode = strings.Repeat("c", 64)
	_, err = c.Check(t.Context(), in)
	require.Equal(t, "MACHINE_MISMATCH", reason(err))
	r.b.MachineHash = ""
	_, err = c.Check(t.Context(), in)
	require.NoError(t, err)
	require.Empty(t, r.b.PendingIP)
	require.Equal(t, in.SourceIP, r.b.IP)
	require.NotEmpty(t, r.b.MachineHash)
	expired := c.now().AddDate(0, 0, -7)
	r.l.ExpiresAt = &expired
	_, err = c.Check(t.Context(), in)
	require.Equal(t, "EXPIRED", reason(err))
	require.Equal(t, "EXPIRED", r.events[len(r.events)-1].Result)
}

// M1-03：格式/激活码生命周期/重绑保持期限及认证错误的独立分支。
func TestM103InvalidActivationAndRebind(t *testing.T) {
	for name, change := range map[string]func(*ActivateInput){"code": func(i *ActivateInput) { i.Code = "bad" }, "uuid": func(i *ActivateInput) { i.Deployment = "bad" }, "ip": func(i *ActivateInput) { i.SourceIP = "bad" }, "machine": func(i *ActivateInput) { i.MachineCode = "bad" }, "credential": func(i *ActivateInput) { i.Credential = "bad" }, "version": func(i *ActivateInput) { i.Version = "" }} {
		t.Run(name, func(t *testing.T) {
			c, _, in, _ := unitClient(t)
			change(&in)
			_, err := c.Activate(t.Context(), in)
			require.Error(t, err)
		})
	}
	for name, change := range map[string]func(*testRepository){"revoked": func(r *testRepository) { r.a.Revoked = true }, "expired": func(r *testRepository) { r.a.ExpiresAt = time.Time{} }, "generation": func(r *testRepository) { r.a.Generation = 2 }, "rebind without activation": func(r *testRepository) { r.a.Purpose = "REBIND" }, "purpose": func(r *testRepository) { r.a.Purpose = "BAD" }} {
		t.Run(name, func(t *testing.T) {
			c, r, in, _ := unitClient(t)
			change(r)
			_, err := c.Activate(t.Context(), in)
			require.Error(t, err)
		})
	}
	c, r, in, _ := activated(t)
	original := *r.l.ExpiresAt
	r.b.Released = true
	r.a.Consumed = false
	r.a.Generation = 2
	r.a.Purpose = "REBIND"
	r.a.BindingID = 0
	r.a.Result = nil
	_, err := c.Activate(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, original, *r.l.ExpiresAt)
	require.Equal(t, uint64(2), r.l.Generation)
	grouped := in.Code[:4] + "-" + in.Code[4:8] + "-" + in.Code[8:12] + "-" + in.Code[12:16] + "-" + in.Code[16:20] + "-" + in.Code[20:]
	value, err := normalizeCode(grouped)
	require.NoError(t, err)
	require.Equal(t, in.Code, value)
	for _, bad := range []string{strings.Repeat("-", 29), strings.Repeat("a", 24), strings.Repeat("$", 24)} {
		_, err := normalizeCode(bad)
		require.Error(t, err)
	}
}
func TestM103AuthenticateAndRecheck(t *testing.T) {
	c, r, in, check := activated(t)
	key, err := base64.RawURLEncoding.DecodeString(in.Credential)
	require.NoError(t, err)
	request := licenseproto.RequestSignature{Method: "POST", Path: "/license/client/v1/check", Deployment: in.Deployment, Timestamp: fmt.Sprint(c.now().Unix()), Nonce: strings.Repeat("a", 32), Body: []byte(`{}`)}
	request.Signature, err = licenseproto.SignRequest(request, key)
	require.NoError(t, err)
	auth, err := c.Authenticate(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, check.Authentication, auth)
	_, err = c.Authenticate(t.Context(), request)
	require.ErrorIs(t, err, licenseproto.ErrReplay)
	r.b.Released = true
	_, err = c.Authenticate(t.Context(), request)
	require.Equal(t, "BINDING_NOT_FOUND", reason(err))
	r.b.Released = false
	r.b.Ciphertext = "invalid!"
	_, err = c.Authenticate(t.Context(), request)
	require.Error(t, err)
	r.b.Ciphertext = base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
	_, err = c.Authenticate(t.Context(), request)
	require.Equal(t, "UNAVAILABLE", reason(err))
}
