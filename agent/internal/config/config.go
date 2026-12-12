package config

import (
	"bytes"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/crypto"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	MasterURL               string `yaml:"master_url"`
	CAFile                  string `yaml:"ca_file"`
	CASHA256                string `yaml:"ca_sha256"`
	MainIP                  string `yaml:"main_ip"`
	Root                    string `yaml:"root"`
	OpenRestyBinary         string `yaml:"openresty_binary"`
	EdgeRoot                string `yaml:"edge_root"`
	ReleasePublicKeyFile    string `yaml:"release_public_key_file"`
	ManagedServices         bool   `yaml:"managed_services"`
	FilebeatRoot            string `yaml:"filebeat_root"`
	ReleaseVersion          string `yaml:"release_version"`
	InsecureDevelopmentHTTP bool   `yaml:"insecure_development_http"`
}

func Load(path string) (Config, error) {
	var cfg Config
	raw, err := crypto.ReadPrivateFile(path, 65536)
	if err != nil {
		return cfg, err
	}
	defer clear(raw)
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if decoder.Decode(&cfg) != nil || decoder.Decode(new(any)) != io.EOF {
		return cfg, fmt.Errorf("AGENT_CONFIG_INVALID")
	}
	return cfg, cfg.Validate()
}
func (c Config) Validate() error {
	u, err := url.Parse(c.MasterURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(c.MasterURL, "\r\n") {
		return fmt.Errorf("AGENT_MASTER_URL_INVALID")
	}
	if _, err = agentproto.MainIPv4(c.MainIP); err != nil {
		return fmt.Errorf("AGENT_MAIN_IP_REQUIRED")
	}
	if c.FilebeatRoot != "" && (!filepath.IsAbs(c.FilebeatRoot) || filepath.Clean(c.FilebeatRoot) != c.FilebeatRoot || c.FilebeatRoot == "/" || c.FilebeatRoot == c.Root || c.FilebeatRoot == c.EdgeDirectory()) {
		return fmt.Errorf("AGENT_FILEBEAT_ROOT_INVALID")
	}
	for _, p := range []string{c.Root, c.OpenRestyBinary} {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			return fmt.Errorf("AGENT_CONFIG_PATH_INVALID")
		}
	}
	if c.EdgeRoot != "" && (!filepath.IsAbs(c.EdgeRoot) || filepath.Clean(c.EdgeRoot) != c.EdgeRoot || c.EdgeRoot == c.Root) {
		return fmt.Errorf("AGENT_EDGE_ROOT_INVALID")
	}
	if u.Scheme == "https" && (!filepath.IsAbs(c.CAFile) || len(c.CASHA256) != 64) {
		return fmt.Errorf("AGENT_CA_REQUIRED")
	}
	return nil
}

func (c Config) EdgeDirectory() string {
	if c.EdgeRoot != "" {
		return c.EdgeRoot
	}
	return filepath.Join(filepath.Dir(c.Root), "edge")
}
