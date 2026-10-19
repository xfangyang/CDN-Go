package main

import (
	conf "cdn-go/api/gen/go/cdn/conf/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/licenseclient"
	"fmt"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"os"
	"time"
)

func newMasterLicense(ctx *bootstrap.Context, infra *infrastructure) (*data.LicenseRuntimeRepo, *biz.LicenseUsecase, func(), error) {
	settings := &conf.MasterLicense{CenterUrl: "https://license.invalid", TimeoutSeconds: 10}
	if raw, ok := ctx.GetCustomConfig("license"); ok {
		cfg, valid := raw.(*conf.MasterLicenseConfig)
		if !valid {
			return nil, nil, nil, fmt.Errorf("invalid license configuration")
		}
		if cfg.License != nil {
			settings = cfg.License
		}
	}
	address := settings.CenterUrl
	if value := os.Getenv("CDN_MASTER_LICENSE_URL"); value != "" {
		address = value
	}
	if address == "" {
		address = "https://license.invalid"
	}
	key, err := licenseclient.BuildKey()
	if err != nil {
		return nil, nil, nil, err
	}
	caFile := settings.CaFile
	if value := os.Getenv("CDN_MASTER_LICENSE_CA_FILE"); value != "" {
		caFile = value
	}
	transport, err := licenseclient.Transport(caFile)
	if err != nil {
		return nil, nil, nil, err
	}
	remote, err := licenseclient.New(address, time.Duration(settings.TimeoutSeconds)*time.Second, key, transport, settings.InsecureDevelopmentHttp)
	if err != nil {
		return nil, nil, nil, err
	}
	repo := data.NewLicenseRuntimeRepo(infra.ent.Client(), infra.secrets, key, licenseclient.MachineCode, ctx.GetConfig().GetData().GetDatabase().GetDriver(), address)
	if err = repo.Initialize(ctx.Context()); err != nil {
		remote.Close()
		return nil, nil, nil, err
	}
	usecase := &biz.LicenseUsecase{Repository: repo, Remote: remote, Machine: licenseclient.MachineCode, Version: version}
	return repo, usecase, remote.Close, nil
}
