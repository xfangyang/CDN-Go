//go:build !development || production

package client

import (
	"cdn-go/agent/internal/config"
	"testing"
)

func TestM302ProductionIgnoresInsecureFlag_R_LIC_10(t *testing.T) {
	_, err := NewHTTP(config.Config{MasterURL: "http://127.0.0.1:18443", MainIP: "192.0.2.30", Root: "/TEST-ONLY/agent", OpenRestyBinary: "/TEST-ONLY/openresty", InsecureDevelopmentHTTP: true})
	if err == nil {
		t.Fatal("production accepted HTTP")
	}
}
