package main

import (
	"bytes"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/nodeartifacts"
	"fmt"
	"os"
	"time"
)

func configuredNodeArtifacts() (*nodeartifacts.Catalog, time.Duration, error) {
	ttl := biz.DefaultInstallTokenTTL
	if raw := os.Getenv("CDN_MASTER_INSTALL_TOKEN_TTL"); raw != "" {
		value, err := time.ParseDuration(raw)
		if err != nil || value <= 0 {
			return nil, 0, fmt.Errorf("invalid install token TTL")
		}
		ttl = value
	}
	file, keyFile := os.Getenv("CDN_MASTER_NODE_CATALOG_FILE"), os.Getenv("CDN_MASTER_RELEASE_PUBLIC_KEY_FILE")
	if file == "" && keyFile == "" {
		return nil, ttl, nil
	}
	if file == "" || keyFile == "" {
		return nil, 0, fmt.Errorf("node catalogue requires a trusted release public key and configuration")
	}
	key, err := nodeartifacts.LoadPublicKey(keyFile)
	if err != nil {
		return nil, 0, err
	}
	grantKey, err := licenseclient.BuildKey()
	if err != nil {
		return nil, 0, err
	}
	if bytes.Equal(key, grantKey) {
		return nil, 0, fmt.Errorf("release and license verification keys must differ")
	}
	catalog, err := nodeartifacts.Load(file, key)
	return catalog, ttl, err
}
