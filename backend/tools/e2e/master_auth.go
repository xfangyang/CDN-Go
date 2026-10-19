package main

import (
	"bytes"
	keycrypto "cdn-go/pkg/crypto"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/redis/go-redis/v9"
	utilcrypto "github.com/tx7do/go-utils/crypto"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type masterLoginResult struct {
	Token      string `json:"access_token"`
	Initial    string `json:"initialPasswordTicket"`
	MustChange bool   `json:"mustChangePassword"`
	MFA        string `json:"mfa_operation_id"`
}

func enableMasterFixtureTLS(configDir, tlsDir string) error {
	path := filepath.Join(configDir, "fixture.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	tls := fmt.Sprintf("    timeout: 10s\n    tls:\n      file:\n        cert_path: %q\n        key_path: %q", filepath.Join(tlsDir, "test-only-cert.pem"), filepath.Join(tlsDir, "test-only-key.pem"))
	return os.WriteFile(path, []byte(strings.Replace(string(raw), "    timeout: 10s", tls, 1)), 0600)
}

func (f *fixture) prepareMasterAuth(env []string) ([]string, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	defer clear(key)
	keys, keyErr := keycrypto.NewKeyring("test-only", map[string][]byte{"test-only": key})
	if keyErr != nil {
		return nil, keyErr
	}
	f.masterSecrets = keys
	raw, err := json.Marshal(map[string]any{"active": "test-only", "keys": map[string][]byte{"test-only": key}})
	if err != nil {
		return nil, err
	}
	path := filepath.Join(f.temp, "master-test-only-keys.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		return nil, err
	}
	f.masterInitialFile = filepath.Join(f.temp, "master-test-only-initial.txt")
	if runtime.GOOS != "linux" {
		dir := filepath.Join(f.temp, "test-only-machine", "etc")
		if err = os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		if err = os.WriteFile(filepath.Join(dir, "machine-id"), []byte("TEST ONLY M2-06 native machine\n"), 0600); err != nil {
			return nil, err
		}
		env = append(env, "CDN_MASTER_TEST_MACHINE_DIR="+filepath.Join(f.temp, "test-only-machine"))
	}
	f.licenseRoots, err = writeLicenseTLS(filepath.Join(f.temp, "license-tls"))
	if err != nil {
		return nil, err
	}
	env = append(env, "CDN_MASTER_LICENSE_CA_FILE="+filepath.Join(f.temp, "license-tls", "test-only-cert.pem"))
	return append(append([]string{}, env...), "CDN_MASTER_KEYS_FILE="+path, "CDN_MASTER_INITIAL_ADMIN_FILE="+f.masterInitialFile), nil
}

func masterJSON(ctx context.Context, client *http.Client, method, endpoint string, value any, headers http.Header, target any) (status int, err error) {
	var body io.Reader
	if value != nil {
		raw, e := json.Marshal(value)
		if e != nil {
			return 0, e
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, err
	}
	if headers != nil {
		request.Header = headers.Clone()
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return 0, fmt.Errorf("local master request failed: %w", err)
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	if response.StatusCode >= 400 {
		return response.StatusCode, nil
	}
	if target != nil {
		err = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(target)
	}
	return response.StatusCode, err
}

func masterPassword(value string) (string, error) {
	raw, err := utilcrypto.AesEncrypt([]byte(value), utilcrypto.DefaultAESKey, nil)
	return base64.StdEncoding.EncodeToString(raw), err
}

func masterLogin(ctx context.Context, client *http.Client, cache *redis.Client, endpoint, portal, username, password string) (masterLoginResult, int, error) {
	var captcha struct {
		ID string `json:"captchaId"`
	}
	status, err := masterJSON(ctx, client, "GET", endpoint+"/api/"+portal+"/v1/captcha", nil, nil, &captcha)
	if err != nil || status != 200 {
		return masterLoginResult{}, status, err
	}
	keys, err := cache.Keys(ctx, "*:captcha:"+captcha.ID).Result()
	if err != nil || len(keys) != 1 {
		return masterLoginResult{}, 0, fmt.Errorf("local CAPTCHA lookup failed")
	}
	answer, err := cache.Get(ctx, keys[0]).Result()
	if err != nil {
		return masterLoginResult{}, 0, err
	}
	encoded, err := masterPassword(password)
	if err != nil {
		return masterLoginResult{}, 0, err
	}
	var result masterLoginResult
	status, err = masterJSON(ctx, client, "POST", endpoint+"/api/"+portal+"/v1/login", map[string]any{"username": username, "password": encoded, "grant_type": "password", "client_type": "admin"}, http.Header{"X-Captcha-Id": {captcha.ID}, "X-Captcha-Value": {answer}}, &result)
	return result, status, err
}

// Exercise the real initial-password gate before baseline browser tests use the administrator.
func (f *fixture) bootstrapMasterPassword(ctx context.Context, endpoint, redisAddress string) (err error) {
	pass, err := os.ReadFile(f.masterInitialFile)
	if err != nil {
		return fmt.Errorf("read isolated master initial password")
	}
	defer clear(pass)
	cache := redis.NewClient(&redis.Options{Addr: redisAddress})
	defer func() { err = errors.Join(err, cache.Close()) }()
	client := &http.Client{Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	result, status, err := masterLogin(ctx, client, cache, endpoint, "admin", "admin", strings.TrimSpace(string(pass)))
	if err != nil {
		return err
	}
	if status != 200 || !result.MustChange || result.Initial == "" || result.Token != "" {
		return fmt.Errorf("master initial-password gate was not enforced (HTTP %d)", status)
	}
	encoded, err := masterPassword(fakePassword)
	if err != nil {
		return err
	}
	status, err = masterJSON(ctx, client, "POST", endpoint+"/api/admin/v1/initial-password", map[string]any{"ticket": result.Initial, "newPassword": encoded}, nil, nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("master initial-password completion HTTP %d", status)
	}
	return nil
}
