package main

import (
	"bytes"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/service"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/nodeartifacts"
	"crypto/ed25519"
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

func configuredAgentSigningPrivateKey() (ed25519.PrivateKey, error) {
	path := os.Getenv("CDN_MASTER_CONFIG_SIGNING_KEY_FILE")
	if path == "" {
		return nil, nil
	}
	key, err := licenseproto.LoadSigningKey(path)
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			clear(key)
		}
	}()
	public := key.Public().(ed25519.PublicKey)
	grant, err := licenseclient.BuildKey()
	if err != nil {
		return nil, err
	}
	if bytes.Equal(public, grant) {
		return nil, fmt.Errorf("node configuration and license verification keys must differ")
	}
	if releasePath := os.Getenv("CDN_MASTER_RELEASE_PUBLIC_KEY_FILE"); releasePath != "" {
		release, err := nodeartifacts.LoadPublicKey(releasePath)
		if err != nil {
			return nil, err
		}
		if bytes.Equal(public, release) {
			return nil, fmt.Errorf("node configuration and release verification keys must differ")
		}
	}
	if filePath := os.Getenv("CDN_MASTER_FILE_SIGNING_KEY_FILE"); filePath != "" {
		root, err := crypto.ReadPrivateFile(filePath, 32)
		if err != nil {
			return nil, err
		}
		same := bytes.Equal(key.Seed(), root)
		clear(root)
		if same {
			return nil, fmt.Errorf("node configuration and file signing roots must differ")
		}
	}
	success = true
	return key, nil
}
func configuredAgentSigningPublicKey() (ed25519.PublicKey, error) {
	key, e := configuredAgentSigningPrivateKey()
	if e != nil || len(key) == 0 {
		return nil, e
	}
	defer clear(key)
	return append(ed25519.PublicKey{}, key.Public().(ed25519.PublicKey)...), nil
}

// defaultOriginCAFiles are the public root bundles of the supported distributions.
var defaultOriginCAFiles = []string{"/etc/ssl/certs/ca-certificates.crt", "/etc/pki/tls/certs/ca-bundle.crt"}

// configuredOriginCA reads the roots nodes use to verify HTTPS upstreams (the origin, or the
// second layer). Without them such websites are left out of the node configuration. / U-065
func configuredOriginCA() (string, error) {
	paths := defaultOriginCAFiles
	explicit := os.Getenv("CDN_MASTER_ORIGIN_CA_FILE")
	if explicit != "" {
		paths = []string{explicit}
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) && explicit == "" {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("ORIGIN_CA_UNREADABLE: %w", err)
		}
		if !x509.NewCertPool().AppendCertsFromPEM(raw) {
			return "", fmt.Errorf("ORIGIN_CA_INVALID: %s", path)
		}
		return string(raw), nil
	}
	return "", nil
}

// configuredNodeConfigRepo adds the website and 四层转发 sources so API and task builds
// sign the same bundle. / M6-slice S3
func configuredNodeConfigRepo(nodes *data.NodeRepo, system *data.SystemRepo, packages *data.UserPackageRepo, certificates *data.CertificateRepo, keys *crypto.Keyring) (*data.NodeConfigRepo, error) {
	key, e := configuredAgentSigningPrivateKey()
	if e != nil {
		return nil, e
	}
	originCA, e := configuredOriginCA()
	if e != nil {
		return nil, e
	}
	configs := data.NewNodeConfigRepo(nodes, system, key)
	configs.Sources = append(configs.Sources, data.SiteSnapshotSource{Packages: packages, Certificates: certificates, Keys: keys, TrustedCAPEM: originCA},
		data.StreamSnapshotSource{Packages: packages})
	return configs, nil
}
func configuredAgentService(ctx *bootstrap.Context, infra *infrastructure, nodes *data.NodeRepo, system *data.SystemRepo, catalog *nodeartifacts.Catalog, configs ...*data.NodeConfigRepo) (*service.AgentService, error) {
	public, err := configuredAgentSigningPublicKey()
	if err != nil {
		return nil, err
	}
	agents := data.NewNodeAgentRepo(nodes, infra.secrets, catalog)
	metrics := &data.NodeMetricRepo{System: system}
	agents.Metrics = metrics
	var versions biz.ConfigRepository
	if len(configs) == 1 && configs[0] != nil {
		versions = configs[0]
		agents.Versions = configs[0]
	}
	wake := &data.AgentWakeup{Client: infra.redis}
	tasks := &data.NodeTaskRepo{Agents: agents, System: system, Wakeup: wake}
	return &service.AgentService{
		Registration: &biz.AgentRegistration{Repository: agents, ConfigSigningPublicKey: public, Now: nodes.Now},
		Heartbeats:   &biz.AgentHeartbeat{Repository: agents, Now: nodes.Now},
		UsageReports: &biz.Usage{Repository: &data.UsageRepo{Agents: agents, Telemetry: metrics,
			Sources: []data.UsageOwnershipSource{data.ResourceUsageOwnership{}}}, Now: nodes.Now},
		Bans:  data.NewBanRepo(nodes, tasks),
		Tasks: &biz.NodeTasks{Repository: tasks, Wakeup: wake, Now: nodes.Now}, Runtime: agents, Artifacts: agents, InstallationBindings: agents, Configurations: versions, Nonces: &data.AgentNonceCache{Client: infra.redis}, Now: nodes.Now,
		Report: func(err error) { ctx.GetLogger().Error(ctx.Context(), "Agent transport failed", "error", err) },
	}, nil
}
