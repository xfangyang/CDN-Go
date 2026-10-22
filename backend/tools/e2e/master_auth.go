package main

import (
	"bytes"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/internal/testtls"
	keycrypto "cdn-go/pkg/crypto"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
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

func (f *fixture) prepareMasterAuth(env []string) ([]string, error) {
	if err := f.prepareMasterTLS(); err != nil {
		return nil, err
	}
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
	signingFile := filepath.Join(f.temp, "master-test-only-file-url.key")
	signingRoot := make([]byte, 32)
	if _, err := rand.Read(signingRoot); err != nil {
		return nil, err
	}
	defer clear(signingRoot)
	if err := os.WriteFile(signingFile, signingRoot, 0600); err != nil {
		return nil, err
	}
	env = append(env, "CDN_MASTER_FILE_SIGNING_KEY_FILE="+signingFile)
	// M3-02: a distinct ephemeral configuration root enables the real machine register route.
	_, configKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	defer clear(configKey)
	configDER, err := x509.MarshalPKCS8PrivateKey(configKey)
	if err != nil {
		return nil, err
	}
	defer clear(configDER)
	configFile := filepath.Join(f.temp, "master-test-only-config-signing.pem")
	if err = os.WriteFile(configFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: configDER}), 0600); err != nil {
		return nil, err
	}
	env = append(env, "CDN_MASTER_CONFIG_SIGNING_KEY_FILE="+configFile)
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
	licenseCA := filepath.Join(f.temp, "license-tls", "test-only-ca.pem")
	masterPEM, err := os.ReadFile(f.masterTLS.CAFile)
	if err != nil {
		return nil, err
	}
	licensePEM, err := os.ReadFile(licenseCA)
	if err != nil {
		return nil, err
	}
	// Node API contexts need both independent local roots; Chromium pins the test-only leaf SPKI.
	if err = os.WriteFile(filepath.Join(f.temp, "test-only-browser-ca.pem"), append(masterPEM, licensePEM...), 0600); err != nil {
		return nil, err
	}
	env = append(env, "CDN_MASTER_LICENSE_CA_FILE="+licenseCA)
	artifacts, err := testnodeartifacts.Create(filepath.Join(f.temp, "test-only-node-artifacts"))
	if err != nil {
		return nil, err
	}
	if err = artifacts.AddUpgrade(); err != nil {
		return nil, err
	}
	env = append(env, "CDN_MASTER_NODE_CATALOG_FILE="+artifacts.ConfigFile, "CDN_MASTER_RELEASE_PUBLIC_KEY_FILE="+artifacts.KeyFile)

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
	client := f.masterHTTPClient(5 * time.Second)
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

func (f *fixture) prepareMasterTLS() error {
	if f.masterTLS.Roots != nil {
		return nil
	}
	material, err := testtls.Write(filepath.Join(f.temp, "master-tls"), "localhost", "admin.cdn.test", "user.cdn.test", "foreign.cdn.test")
	if err != nil {
		return err
	}
	f.masterTLS = material
	return nil
}

func (f *fixture) masterHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: f.masterTLS.Roots, MinVersion: tls.VersionTLS12}}}
}
