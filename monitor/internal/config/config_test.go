package config

import (
	"strings"
	"testing"
)

// M4-05/U-063: omitted runtime parameters or transport downgrade never acquire defaults.
func TestM405ExplicitConfiguration(t *testing.T) {
	c := Config{MasterURL: "https://master.example.invalid:9443", Root: "/opt/cdn-go/monitor", CAFile: "/opt/cdn-go/monitor/conf/ca.pem", CASHA256: strings.Repeat("a", 64), HeartbeatIntervalSeconds: 10, PollIntervalSeconds: 2, RequestTimeoutMS: 1000, Concurrency: 4}
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*Config){func(c *Config) { c.MasterURL = "http://master.example.invalid" }, func(c *Config) { c.MasterURL = "https://user:secret@master.example.invalid" }, func(c *Config) { c.MasterURL += "/agent/v1" }, func(c *Config) { c.HeartbeatIntervalSeconds = 0 }, func(c *Config) { c.PollIntervalSeconds = 0 }, func(c *Config) { c.RequestTimeoutMS = 0 }, func(c *Config) { c.Concurrency = 0 }, func(c *Config) { c.CASHA256 = "FAKE" }, func(c *Config) { c.Root = "/" }} {
		copy := c
		mutate(&copy)
		if e := copy.Validate(); e == nil {
			t.Fatal(copy)
		}
	}
}
