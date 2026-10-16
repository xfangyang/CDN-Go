package main

import (
	"bytes"
	"crypto/ed25519"
	"fmt"
	"os"
	"strconv"
	"time"

	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/licenseproto"
)

func releaseServices(d *data.Data, grant ed25519.PublicKey, report func(error)) (*service.ReleaseServices, func() error, error) {
	path := os.Getenv("CDN_LICENSE_RELEASE_KEY_FILE")
	if path == "" {
		path = "/opt/cdn-go/conf/keys/release-signing.pem"
	}
	key, err := licenseproto.LoadSigningKey(path)
	if err != nil {
		return nil, nil, err
	}
	defer clear(key)
	public := key.Public().(ed25519.PublicKey)
	if bytes.Equal(public, grant) {
		return nil, nil, fmt.Errorf("release and license signing keys must be different")
	}
	root := os.Getenv("CDN_LICENSE_RELEASE_DIR")
	if root == "" {
		root = "/opt/cdn-go/data/license-releases"
	}
	maxBytes := int64(2 << 30)
	if raw := os.Getenv("CDN_LICENSE_RELEASE_MAX_BYTES"); raw != "" {
		maxBytes, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || maxBytes < 1 || maxBytes > 1<<40 {
			return nil, nil, fmt.Errorf("invalid release size limit")
		}
	}
	ttl := 15 * time.Minute
	if raw := os.Getenv("CDN_LICENSE_DOWNLOAD_TOKEN_TTL"); raw != "" {
		ttl, err = time.ParseDuration(raw)
		if err != nil || ttl <= 0 || ttl > 24*time.Hour {
			return nil, nil, fmt.Errorf("invalid download token TTL")
		}
	}
	storage, err := data.NewReleaseStorage(root, maxBytes)
	if err != nil {
		return nil, nil, err
	}
	repo := data.NewReleaseRepo(d)
	releases := &biz.Releases{Repo: repo, Storage: storage, Key: public}
	return &service.ReleaseServices{Releases: releases, Downloads: service.NewDownloads(releases, repo, time.Now, ttl), UploadLimit: maxBytes, Report: report}, storage.Close, nil
}
