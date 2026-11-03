package config

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"path/filepath"
	"strings"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/monitorproto"
	"go.yaml.in/yaml/v3"
)

var ErrInvalid = errors.New("MONITOR_CONFIG_INVALID")

type Config struct {
	MasterURL                string `yaml:"master_url"`
	Root                     string `yaml:"root"`
	CAFile                   string `yaml:"ca_file"`
	CASHA256                 string `yaml:"ca_sha256"`
	ProbeCAFile              string `yaml:"probe_ca_file"`
	HeartbeatIntervalSeconds uint32 `yaml:"heartbeat_interval_seconds"`
	PollIntervalSeconds      uint32 `yaml:"poll_interval_seconds"`
	RequestTimeoutMS         uint32 `yaml:"request_timeout_ms"`
	Concurrency              uint32 `yaml:"concurrency"`
}

func (c Config) Runtime() *pb.RuntimeParameters {
	return &pb.RuntimeParameters{HeartbeatIntervalSeconds: c.HeartbeatIntervalSeconds, PollIntervalSeconds: c.PollIntervalSeconds, RequestTimeoutMs: c.RequestTimeoutMS, Concurrency: c.Concurrency}
}
func Load(path string) (Config, error) {
	var c Config
	raw, e := crypto.ReadPrivateFile(path, 65536)
	if e != nil {
		return c, e
	}
	defer clear(raw)
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF {
		return c, ErrInvalid
	}
	return c, c.Validate()
}
func (c Config) Validate() error {
	u, e := url.Parse(c.MasterURL)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.ContainsAny(c.MasterURL, "\r\n") {
		return ErrInvalid
	}
	for _, p := range []string{c.Root, c.CAFile} {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p || p == "/" {
			return ErrInvalid
		}
	}
	if c.ProbeCAFile != "" && (!filepath.IsAbs(c.ProbeCAFile) || filepath.Clean(c.ProbeCAFile) != c.ProbeCAFile) {
		return ErrInvalid
	}
	b, e := hex.DecodeString(c.CASHA256)
	if e != nil || len(b) != 32 || strings.ToLower(c.CASHA256) != c.CASHA256 {
		return ErrInvalid
	}
	return monitorproto.ValidateRuntime(c.Runtime())
}
