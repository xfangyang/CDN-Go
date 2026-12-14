package biz

import (
	"strings"
	"testing"

	kerrors "github.com/go-kratos/kratos/v2/errors"

	pb "cdn-go/api/gen/go/cdn/service/v1"
)

// M6-03 A3 / §9.9 健康检查: defaults, normalisation and the DTO round trip.
func TestM603NormalizeSiteHealthCheck(t *testing.T) {
	origin := func(h *pb.SiteHealthCheck) *pb.SiteOrigin {
		return &pb.SiteOrigin{Servers: []*pb.SiteOriginServer{{Address: "203.0.113.10"}}, HealthCheck: h}
	}
	out, err := NormalizeSiteOrigin(origin(nil), false)
	if err != nil || out.HealthCheck != nil || SiteOriginDTO(out).HealthCheck != nil {
		t.Fatal("no check by default", out.HealthCheck, err)
	}
	out, err = NormalizeSiteOrigin(origin(&pb.SiteHealthCheck{}), false)
	if err != nil || out.HealthCheck.Path != "/" || len(out.HealthCheck.Statuses) != 1 || out.HealthCheck.Statuses[0] != 200 {
		t.Fatal("defaults", out.HealthCheck, err)
	}
	out, err = NormalizeSiteOrigin(origin(&pb.SiteHealthCheck{Host: " Health.Test.Invalid:8080 ", Path: "/ping", Statuses: []uint32{200, 204, 200}}), false)
	if err != nil || out.HealthCheck.Host != "health.test.invalid:8080" || len(out.HealthCheck.Statuses) != 2 {
		t.Fatal("normalise", out.HealthCheck, err)
	}
	dto := SiteOriginDTO(out).GetHealthCheck()
	if dto.GetPath() != "/ping" || dto.GetHost() != "health.test.invalid:8080" || len(dto.GetStatuses()) != 2 {
		t.Fatal("dto", dto)
	}
	for name, bad := range map[string]*pb.SiteHealthCheck{
		"path":     {Path: "ping"},
		"space":    {Path: "/a b"},
		"status":   {Statuses: []uint32{700}},
		"wildcard": {Host: "*.test.invalid"},
	} {
		if _, err := NormalizeSiteOrigin(origin(bad), false); kerrors.Reason(err) != "SITE_INVALID_HEALTH_CHECK" {
			t.Fatal(name, err)
		}
	}
}

// M6-03 A3 / §9.9 HTTP/3 needs HTTPS listeners and round-trips through the DTO.
func TestM603NormalizeSiteHTTP3(t *testing.T) {
	ports := SitePorts{HTTPEnabled: true, HTTPPorts: []int{80}, HTTPSEnabled: true, HTTPSPorts: []int{443}}
	out, err := NormalizeSiteHTTPS(&pb.SiteHTTPS{Http3: true}, ports)
	if err != nil || !out.HTTP3 || !SiteHTTPSDTO(out).GetHttp3() {
		t.Fatal("http3", out, err)
	}
	if _, err = NormalizeSiteHTTPS(&pb.SiteHTTPS{Http3: true}, SitePorts{HTTPEnabled: true, HTTPPorts: []int{80}}); kerrors.Reason(err) != "SITE_INVALID_HTTPS" {
		t.Fatal("HTTP/3 without HTTPS", err)
	}
}

// M6-03 A3 / §9.9 负载方式、回源超时、长连接、回源 SSL 协议与 SSL 配置.
func TestM603OriginTuningAndSSLMode(t *testing.T) {
	backup := pb.SiteOriginRole_SITE_ORIGIN_ROLE_BACKUP
	origin := &pb.SiteOrigin{Servers: []*pb.SiteOriginServer{{Address: "203.0.113.10"}, {Address: "203.0.113.11", Role: &backup}},
		LoadMethod: pb.SiteLoadMethod_SITE_LOAD_METHOD_LEAST_CONN.Enum(), ConnectTimeout: 10, ReadTimeout: 300, Keepalive: true,
		SslProtocols: []string{"tlsv1.3", "TLSv1.2"}}
	out, err := NormalizeSiteOrigin(origin, false)
	if err != nil || out.LoadMethod != "LEAST_CONN" || out.ConnectTimeout != 10 || !out.Keepalive || strings.Join(out.SSLProtocols, ",") != "TLSv1.2,TLSv1.3" {
		t.Fatal("tuning", out, err)
	}
	dto := SiteOriginDTO(out)
	if dto.GetLoadMethod() != pb.SiteLoadMethod_SITE_LOAD_METHOD_LEAST_CONN || dto.GetReadTimeout() != 300 || len(dto.GetSslProtocols()) != 2 {
		t.Fatal("dto", dto)
	}
	origin.LoadMethod = pb.SiteLoadMethod_SITE_LOAD_METHOD_URL_HASH.Enum()
	if _, err = NormalizeSiteOrigin(origin, false); kerrors.Reason(err) != "SITE_ORIGIN_BACKUP_WITH_IP_HASH" {
		t.Fatal("URL hash has no backup", err)
	}
	origin.LoadMethod, origin.ConnectTimeout = nil, 76
	if _, err = NormalizeSiteOrigin(origin, false); kerrors.Reason(err) != "SITE_INVALID_ORIGIN_TUNING" {
		t.Fatal("connect timeout", err)
	}
	origin.ConnectTimeout, origin.SslProtocols = 0, []string{"SSLv3"}
	if _, err = NormalizeSiteOrigin(origin, false); kerrors.Reason(err) != "SITE_INVALID_ORIGIN_TUNING" {
		t.Fatal("origin protocol", err)
	}

	ports := SitePorts{HTTPEnabled: true, HTTPPorts: []int{80}, HTTPSEnabled: true, HTTPSPorts: []int{443}}
	h, err := NormalizeSiteHTTPS(&pb.SiteHTTPS{SslMode: pb.SiteSslMode_SITE_SSL_MODE_COMPATIBLE, OcspStapling: true}, ports)
	if p, c := h.SiteTLSOptions(); err != nil || len(p) != 4 || c != CompatibleSSLCiphers || !h.OCSPStapling {
		t.Fatal("compatible", h, err)
	}
	if p, c := DefaultSiteHTTPS().SiteTLSOptions(); p != nil || c != "" || SiteHTTPSDTO(DefaultSiteHTTPS()).GetSslMode() != pb.SiteSslMode_SITE_SSL_MODE_RECOMMENDED {
		t.Fatal("recommended keeps the node default")
	}
	h, err = NormalizeSiteHTTPS(&pb.SiteHTTPS{SslMode: pb.SiteSslMode_SITE_SSL_MODE_CUSTOM, SslProtocols: []string{"TLSv1.2"}, SslCiphers: "ECDHE-RSA-AES128-GCM-SHA256"}, ports)
	if err != nil || SiteHTTPSDTO(h).GetSslCiphers() != "ECDHE-RSA-AES128-GCM-SHA256" {
		t.Fatal("custom", h, err)
	}
	for name, bad := range map[string]*pb.SiteHTTPS{
		"no protocols": {SslMode: pb.SiteSslMode_SITE_SSL_MODE_CUSTOM},
		"cipher":       {SslMode: pb.SiteSslMode_SITE_SSL_MODE_CUSTOM, SslProtocols: []string{"TLSv1.2"}, SslCiphers: "a b"},
		"quic tls12":   {SslMode: pb.SiteSslMode_SITE_SSL_MODE_CUSTOM, SslProtocols: []string{"TLSv1.2"}, Http3: true},
	} {
		if _, err := NormalizeSiteHTTPS(bad, ports); kerrors.Reason(err) != "SITE_INVALID_HTTPS" {
			t.Fatal(name, err)
		}
	}
}
