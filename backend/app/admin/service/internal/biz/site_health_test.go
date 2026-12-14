package biz

import (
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
