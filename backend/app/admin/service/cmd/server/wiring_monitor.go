package main

import (
	conf "cdn-go/api/gen/go/cdn/conf/v1"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/server"
	"cdn-go/app/admin/service/internal/service"
	"cdn-go/pkg/monitorinstaller"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"os"
	"strings"
)

func configuredMonitor(ctx *bootstrap.Context, nodes *data.NodeRepo, system *data.SystemRepo, refs *data.DNSNodeReferences) (*data.MonitorRepo, error) {
	catalog, e := data.LoadMonitorArtifactCatalog(os.Getenv("CDN_MASTER_MONITOR_ARTIFACT_CATALOG_FILE"), os.Getenv("CDN_MASTER_RELEASE_PUBLIC_KEY_FILE"))
	if e != nil {
		return nil, e
	}
	configureMonitorFixtureReferences(refs.Lines)
	r := data.NewMonitorRepo(nodes, system, refs.Lines)
	r.Artifacts = catalog
	refs.Monitors = r
	refs.Lines.Monitors = r
	refs.Lines.MonitorAvailability = r.RouteAvailable
	refs.DNS.MonitorGuard = r.GuardDNS
	refs.DNS.MonitorReadback = r.ConfirmDNSReadback
	r.InstallationPreview = func() (string, string, string, []string) {
		value, ok := ctx.GetCustomConfig("portal")
		cfg, valid := value.(*conf.MasterPortalConfig)
		if !ok || !valid {
			return "", "", "", []string{"COMMUNICATION_UNCONFIGURED"}
		}
		trust, reason := server.MonitorInstallationReadiness(cfg.GetPortal().GetCommunication(), os.Getenv("CDN_MASTER_COMMUNICATION_PUBLIC_URL"), os.Getenv("CDN_MASTER_RELEASE_PUBLIC_KEY_FILE"), catalog)
		if reason != "" {
			return "", "", "", []string{reason}
		}
		digest := sha256.Sum256(monitorinstaller.Script)
		quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", "'\"'\"'") + "'" }
		script := fmt.Sprintf("set -eu\nCA_FILE=/etc/cdn-monitor/trust/master-ca.pem\nRELEASE_KEY_FILE=/etc/cdn-monitor/trust/release.pem\ntest \"$(openssl x509 -in \"$CA_FILE\" -outform DER | openssl dgst -sha256 | awk '{print $NF}')\" = %s\nINSTALL_SCRIPT=$(mktemp)\ntrap 'rm -f \"$INSTALL_SCRIPT\"; unset CDN_MONITOR_INSTALL_TOKEN' EXIT\ncurl --fail --silent --show-error --cacert \"$CA_FILE\" --output \"$INSTALL_SCRIPT\" %s\ntest \"$(openssl dgst -sha256 \"$INSTALL_SCRIPT\" | awk '{print $NF}')\" = %s\nread -r -s -p '安装令牌: ' CDN_MONITOR_INSTALL_TOKEN\nprintf '\\n'\nexport CDN_MONITOR_INSTALL_TOKEN\nsh \"$INSTALL_SCRIPT\" --master-url %s --ca-file \"$CA_FILE\" --ca-sha256 %s --release-public-key-file \"$RELEASE_KEY_FILE\" --release-public-key-sha256 %s --version '<VERSION>'\n", quote(trust.CASHA256), quote(trust.MasterURL+"/monitor/install.sh"), quote(hex.EncodeToString(digest[:])), quote(trust.MasterURL), quote(trust.CASHA256), quote(trust.ReleasePublicKeySHA256))
		return trust.MasterURL, trust.CASHA256, "bash -c " + quote(script), nil
	}
	return r, nil
}
func configuredMonitorControl(ctx *bootstrap.Context, r *data.MonitorRepo, infra *infrastructure) *service.MonitorControlService {
	return &service.MonitorControlService{Repo: r, Nonces: &data.MonitorNonceCache{Client: infra.redis}, Now: r.Nodes.Now, Report: func(e error) {
		ctx.NewLoggerHelper("monitor/communication").Errorf(ctx.Context(), "monitor communication: %v", e)
	}}
}
