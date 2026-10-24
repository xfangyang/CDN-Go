// M4-01: explicitly record rejected authentication using only built-in FAKE_M401 credentials.
// No DNS mutations and no real credentials or account data are used.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	dns "cdn-go/pkg/dnsprovider"
)

type transport struct {
	response *recording
}

type recording struct {
	Source      string `json:"source"`
	Captured    string `json:"captured_utc"`
	Credentials string `json:"credentials"`
	Method      string `json:"method"`
	URL         string `json:"url"`
	Status      int    `json:"status"`
	Body        string `json:"body"`
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	t.response = &recording{Source: "live_readonly_auth_failure", Captured: time.Now().UTC().Format(time.RFC3339), Credentials: "Obvious FAKE_M401 values only; no real account or DNS write", Method: req.Method, URL: req.URL.String(), Status: resp.StatusCode, Body: string(body)}
	return resp, nil
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: capture-auth OUTPUT_DIRECTORY (fake credentials, read-only)")
		os.Exit(2)
	}
	root := os.Args[1]
	if entries, err := os.ReadDir(root); err == nil && len(entries) != 0 {
		fmt.Fprintln(os.Stderr, "output directory must be empty; retained recordings will not be overwritten")
		os.Exit(2)
	} else if err != nil && !os.IsNotExist(err) {
		fmt.Fprintln(os.Stderr, "cannot inspect output directory")
		os.Exit(2)
	}
	if err := os.MkdirAll(root, 0755); err != nil {
		fmt.Fprintln(os.Stderr, "cannot create output directory")
		os.Exit(2)
	}
	rows := []struct {
		name, provider string
		creds          map[string]string
	}{
		{"aliyun", "aliyun", map[string]string{"access_key_id": "FAKE_M401_ACCESS_ID", "access_key_secret": "FAKE_M401_SECRET"}},
		{"dnspod_tc", "dnspod", map[string]string{"secret_id": "FAKE_M401_SECRET_ID", "secret_key": "FAKE_M401_SECRET"}},
		{"dnspod_token", "dnspod", map[string]string{"login_token": "0,FAKE_M401_LOGIN_TOKEN"}},
		{"dnspod_intl", "dnspod_intl", map[string]string{"login_token": "0,FAKE_M401_LOGIN_TOKEN"}},
		{"huaweicloud", "huaweicloud", map[string]string{"access_key": "FAKE_M401_ACCESS_ID", "secret_key": "FAKE_M401_SECRET"}},
		{"cloudflare", "cloudflare", map[string]string{"api_token": "FAKE_M401_CLOUDFLARE_TOKEN"}},
	}
	var wg sync.WaitGroup
	var failed atomic.Bool
	for _, row := range rows {
		wg.Add(1)
		go func() {
			defer wg.Done()
			recorder := &transport{}
			p, err := dns.New(dns.Config{Provider: row.provider, Credentials: row.creds, ContactEmail: "m401@example.invalid", HTTPClient: &http.Client{Transport: recorder, Timeout: 25 * time.Second}})
			if err == nil {
				err = p.VerifyCredentials(context.Background())
			}
			if err == nil || recorder.response == nil {
				failed.Store(true)
				fmt.Println(row.name, "NO_RECORDING", err)
				return
			}
			raw, e := json.MarshalIndent(recorder.response, "", "  ")
			if e != nil {
				panic(e)
			}
			if e = os.WriteFile(filepath.Join(root, row.name+"_auth.json"), append(raw, '\n'), 0644); e != nil {
				panic(e)
			}
			fmt.Println(row.name, "RECORDED", recorder.response.Status, err)
		}()
	}
	wg.Wait()
	if failed.Load() {
		os.Exit(1)
	}
}
