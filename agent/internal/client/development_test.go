//go:build development && !production

package client

import (
	"cdn-go/agent/internal/config"
	"testing"
)

func TestM302DevelopmentHTTPRequiresExplicitFlag_R_LIC_10(t *testing.T) {
	cfg := config.Config{MasterURL: "http://127.0.0.1:18443", MainIP: "192.0.2.30", Root: "/TEST-ONLY/agent", OpenRestyBinary: "/TEST-ONLY/openresty"}
	if _, err := NewHTTP(cfg); err == nil {
		t.Fatal("implicit development HTTP was accepted")
	}
	cfg.InsecureDevelopmentHTTP = true
	c, err := NewHTTP(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c.CloseIdleConnections()
}
