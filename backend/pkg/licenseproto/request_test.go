package licenseproto

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memoryNonces struct {
	mu    sync.Mutex
	now   time.Time
	until map[string]time.Time
	calls int
	err   error
}

func (s *memoryNonces) Claim(ctx context.Context, deployment, nonce string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if s.err != nil {
		return false, s.err
	}
	if ttl != NonceRetention {
		return false, errors.New("wrong retention")
	}
	key := deployment + ":" + nonce
	if s.now.Before(s.until[key]) {
		return false, nil
	}
	if s.until == nil {
		s.until = make(map[string]time.Time)
	}
	s.until[key] = s.now.Add(ttl)
	return true, nil
}

func requestVector(t testing.TB) (RequestSignature, []byte, time.Time) {
	t.Helper()
	v := loadVectors(t)
	key := sha256.Sum256([]byte(v.Request.CredentialLabel))
	stamp, err := strconv.ParseInt(v.Request.Timestamp, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return RequestSignature{Method: v.Request.Method, Path: v.Request.Path, Deployment: v.Request.Deployment, Timestamp: v.Request.Timestamp, Nonce: v.Request.Nonce, Body: []byte(v.Request.Body), Signature: v.Request.Signature}, key[:], time.Unix(stamp, 0)
}

func TestM102IndependentRequestVector(t *testing.T) {
	v := loadVectors(t)
	r, key, now := requestVector(t)
	input, err := RequestSigningInput(r)
	if err != nil || string(input) != v.Request.SigningInput {
		t.Fatalf("input: %v", err)
	}
	body := sha256.Sum256(r.Body)
	if hex.EncodeToString(body[:]) != v.Request.BodySHA256 {
		t.Fatal("body digest mismatch")
	}
	sig, err := SignRequest(r, key)
	if err != nil || sig != v.Request.Signature {
		t.Fatalf("reference HMAC mismatch: %v", err)
	}
	store := &memoryNonces{now: now}
	if err = VerifyRequest(t.Context(), r, r.Deployment, key, now, store); err != nil {
		t.Fatal(err)
	}
	if err = VerifyRequest(t.Context(), r, r.Deployment, key, now, store); !errors.Is(err, ErrReplay) {
		t.Fatal(err)
	}
	// Open API's extra QUERY line is not the license protocol. / 不能沿用开放 API 的 QUERY 行。
	wrongInput := strings.Replace(string(input), "\n"+r.Timestamp, "\n\n"+r.Timestamp, 1)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(wrongInput))
	r.Signature = hex.EncodeToString(mac.Sum(nil))
	if err = VerifyRequest(t.Context(), r, r.Deployment, key, now, &memoryNonces{now: now}); !errors.Is(err, ErrSignature) {
		t.Fatal(err)
	}
}

func TestM102RequestTamperAndNonceOrder(t *testing.T) {
	r, key, now := requestVector(t)
	for name, mutate := range map[string]func(*RequestSignature){
		"body whitespace": func(r *RequestSignature) { r.Body = append([]byte(" "), r.Body...) },
		"body value":      func(r *RequestSignature) { r.Body = []byte(`{"nodeCount":3}`) },
		"method":          func(r *RequestSignature) { r.Method = "GET" }, "path": func(r *RequestSignature) { r.Path += "/other" },
		"timestamp": func(r *RequestSignature) { r.Timestamp = "1791849601" }, "nonce": func(r *RequestSignature) { r.Nonce = strings.Repeat("1", 32) },
		"deployment": func(r *RequestSignature) { r.Deployment = "22345678-1234-4234-8234-123456789abc" },
		"signature":  func(r *RequestSignature) { r.Signature = strings.ToUpper(r.Signature) },
	} {
		t.Run(name, func(t *testing.T) {
			changed := r
			mutate(&changed)
			store := &memoryNonces{now: now}
			if err := VerifyRequest(t.Context(), changed, r.Deployment, key, now, store); !errors.Is(err, ErrSignature) {
				t.Fatal(err)
			}
			if store.calls != 0 {
				t.Fatal("invalid authentication consumed nonce")
			}
			if err := VerifyRequest(t.Context(), r, r.Deployment, key, now, store); err != nil {
				t.Fatal("valid request blocked", err)
			}
		})
	}
	wrongKey := sha256.Sum256([]byte("CDN-GO TEST ONLY WRONG HMAC KEY"))
	if err := VerifyRequest(t.Context(), r, r.Deployment, wrongKey[:], now, &memoryNonces{now: now}); !errors.Is(err, ErrSignature) {
		t.Fatal(err)
	}
	if _, err := SignRequest(r, nil); !errors.Is(err, ErrKey) {
		t.Fatal(err)
	}
	if err := VerifyRequest(t.Context(), r, r.Deployment, key, now, nil); !errors.Is(err, ErrNonceStore) {
		t.Fatal(err)
	}
	cause := errors.New("fake Redis unavailable")
	store := &memoryNonces{now: now, err: cause}
	if err := VerifyRequest(t.Context(), r, r.Deployment, key, now, store); !errors.Is(err, ErrNonceStore) || !errors.Is(err, cause) {
		t.Fatal(err)
	}
	store.err = nil
	if err := VerifyRequest(t.Context(), r, r.Deployment, key, now, store); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	store = &memoryNonces{now: now}
	if err := VerifyRequest(ctx, r, r.Deployment, key, now, store); !errors.Is(err, context.Canceled) || store.calls != 0 {
		t.Fatal(err)
	}
}

func TestM102TimestampWindowAndNonceRetention(t *testing.T) {
	r, key, now := requestVector(t)
	for _, seconds := range []int64{-301, -300, -299, 0, 299, 300, 301} {
		t.Run(strconv.FormatInt(seconds, 10), func(t *testing.T) {
			changed := r
			changed.Timestamp = strconv.FormatInt(now.Unix()+seconds, 10)
			var err error
			changed.Signature, err = SignRequest(changed, key)
			if err != nil {
				t.Fatal(err)
			}
			store := &memoryNonces{now: now}
			err = VerifyRequest(t.Context(), changed, r.Deployment, key, now, store)
			if seconds < -300 || seconds > 300 {
				if !errors.Is(err, ErrTimestamp) || store.calls != 0 {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
	store := &memoryNonces{now: now}
	if err := VerifyRequest(t.Context(), r, r.Deployment, key, now, store); err != nil {
		t.Fatal(err)
	}
	for _, elapsed := range []time.Duration{599 * time.Second, 600 * time.Second} {
		store.now = now.Add(elapsed)
		r.Timestamp = strconv.FormatInt(store.now.Unix(), 10)
		var err error
		r.Signature, err = SignRequest(r, key)
		if err != nil {
			t.Fatal(err)
		}
		err = VerifyRequest(t.Context(), r, r.Deployment, key, store.now, store)
		if elapsed < NonceRetention {
			if !errors.Is(err, ErrReplay) {
				t.Fatal(err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
	// Same nonce in another trusted deployment is a different scope. / 不同可信部署的 nonce 独立。
	r.Deployment = "22345678-1234-4234-8234-123456789abc"
	var err error
	r.Signature, err = SignRequest(r, key)
	if err != nil {
		t.Fatal(err)
	}
	if err = VerifyRequest(t.Context(), r, r.Deployment, key, store.now, store); err != nil {
		t.Fatal(err)
	}
}

func TestM102ConcurrentNonceClaim(t *testing.T) {
	r, key, now := requestVector(t)
	store := &memoryNonces{now: now}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			err := VerifyRequest(t.Context(), r, r.Deployment, key, now, store)
			if err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, ErrReplay) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatal("nonce was not exclusive")
	}
}

func TestM102RejectsMalformedRequestFields(t *testing.T) {
	r, key, _ := requestVector(t)
	for _, stamp := range []string{"", "0", "01", "-1", "+1", "1.0", "1e9", "9223372036854775808", "1791849600\n"} {
		changed := r
		changed.Timestamp = stamp
		if _, err := SignRequest(changed, key); !errors.Is(err, ErrTimestamp) {
			t.Fatal(stamp, err)
		}
	}
	for _, path := range []string{"", "relative", "https://example.test/check", "//example.test/check", "/check?", "/check?a=1", "/check#x", "/check\nx", "/%zz", "/hello world"} {
		changed := r
		changed.Path = path
		if _, err := SignRequest(changed, key); !errors.Is(err, ErrInvalid) {
			t.Fatal(path, err)
		}
	}
	for _, mutate := range []func(*RequestSignature){func(r *RequestSignature) { r.Method = "post" }, func(r *RequestSignature) { r.Method = "POST\nGET" }, func(r *RequestSignature) { r.Nonce = "short" }, func(r *RequestSignature) { r.Nonce = strings.Repeat("A", 32) }, func(r *RequestSignature) { r.Deployment = "bad" }, func(r *RequestSignature) { r.Body = make([]byte, MaxDocumentBytes+1) }} {
		changed := r
		mutate(&changed)
		if _, err := SignRequest(changed, key); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for range 100 {
		nonce, err := NewNonce()
		if err != nil || !noncePattern.MatchString(nonce) || seen[nonce] {
			t.Fatal("nonce generation", err)
		}
		seen[nonce] = true
	}
}
