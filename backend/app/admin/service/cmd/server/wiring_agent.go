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
	"fmt"
	"os"

	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

func configuredAgentSigningPublicKey() (ed25519.PublicKey, error) {
	path := os.Getenv("CDN_MASTER_CONFIG_SIGNING_KEY_FILE")
	if path == "" {
		return nil, nil
	}
	key, err := licenseproto.LoadSigningKey(path)
	if err != nil {
		return nil, err
	}
	defer clear(key)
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
	return append(ed25519.PublicKey{}, public...), nil
}
func configuredAgentService(ctx *bootstrap.Context, infra *infrastructure, nodes *data.NodeRepo, system *data.SystemRepo, catalog *nodeartifacts.Catalog) (*service.AgentService, error) {
	public, err := configuredAgentSigningPublicKey()
	if err != nil {
		return nil, err
	}
	agents := data.NewNodeAgentRepo(nodes, infra.secrets, catalog)
	wake := &data.AgentWakeup{Client: infra.redis}
	tasks := &data.NodeTaskRepo{Agents: agents, System: system, Wakeup: wake}
	return &service.AgentService{
		Registration: &biz.AgentRegistration{Repository: agents, ConfigSigningPublicKey: public, Now: nodes.Now},
		Heartbeats:   &biz.AgentHeartbeat{Repository: agents, Now: nodes.Now},
		Tasks:        &biz.NodeTasks{Repository: tasks, Wakeup: wake, Now: nodes.Now}, Runtime: agents, Artifacts: agents, Nonces: &data.AgentNonceCache{Client: infra.redis}, Now: nodes.Now,
		Report: func(err error) { ctx.GetLogger().Error(ctx.Context(), "Agent transport failed", "error", err) },
	}, nil
}
