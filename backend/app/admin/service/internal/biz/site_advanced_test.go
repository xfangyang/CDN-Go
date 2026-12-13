package biz

import (
	"strings"
	"testing"

	kerrors "github.com/go-kratos/kratos/v2/errors"

	pb "cdn-go/api/gen/go/cdn/service/v1"
)

// M6-03 / §9.9 高级设置: new sites send X-Real-IP; each sub-setting reports its own reason.
func TestM603NormalizeSiteAdvanced(t *testing.T) {
	def, err := NormalizeSiteAdvanced(nil, false)
	if err != nil || len(def.RequestHeaders) != 1 || def.RequestHeaders[0].Name != "X-Real-IP" || def.RequestHeaders[0].Value != "$client_ip" {
		t.Fatal("default advanced", def, err)
	}
	if SiteAdvancedIsEmpty(def) || !SiteAdvancedIsEmpty(EmptySiteAdvanced()) {
		t.Fatal("empty detection")
	}
	in := &pb.SiteAdvanced{Websocket: true,
		Hotlink:   &pb.SiteHotlink{Mode: pb.SiteHotlinkMode_SITE_HOTLINK_MODE_DENY, Domains: []string{" Evil.Test.Invalid. ", "evil.test.invalid"}},
		Redirects: []*pb.SiteRedirect{{Host: "Old.Test.Invalid", Pattern: "^/a", Target: " https://new.test.invalid ", Code: 302, KeepPath: true}},
		ErrorPages: []*pb.SiteErrorPage{{Code: "50x", Html: "<p>x</p>"}, {Code: "404", Html: "<p>y</p>"}}}
	if _, err := NormalizeSiteAdvanced(in, false); kerrors.Reason(err) != "SITE_WEBSOCKET_NOT_ALLOWED" {
		t.Fatal("WebSocket needs the package feature", err)
	}
	out, err := NormalizeSiteAdvanced(in, true)
	if err != nil {
		t.Fatal(err)
	}
	if out.Hotlink.Mode != "DENY" || len(out.Hotlink.Domains) != 1 || out.Hotlink.Domains[0] != "evil.test.invalid" ||
		out.Redirects[0].Host != "old.test.invalid" || out.Redirects[0].Target != "https://new.test.invalid" ||
		out.ErrorPages[0].Code != "404" || len(out.RequestHeaders) != 0 {
		t.Fatal("normalized", out)
	}
	back := SiteAdvancedDTO(out)
	if again, err := NormalizeSiteAdvanced(back, true); err != nil || len(again.ErrorPages) != 2 || again.Hotlink.Mode != "DENY" {
		t.Fatal("DTO round trip", again, err)
	}
	for reason, bad := range map[string]*pb.SiteAdvanced{
		"SITE_INVALID_REDIRECT":   {Redirects: []*pb.SiteRedirect{{Target: "ftp://x.test.invalid", Code: 301}}},
		"SITE_INVALID_HOTLINK":    {Hotlink: &pb.SiteHotlink{Mode: pb.SiteHotlinkMode_SITE_HOTLINK_MODE_ALLOW, Domains: []string{"a b"}}},
		"SITE_INVALID_HEADER":     {RequestHeaders: []*pb.SiteHeader{{Name: "Host", Value: "x"}}},
		"SITE_INVALID_ERROR_PAGE": {ErrorPages: []*pb.SiteErrorPage{{Code: "403", Html: "x"}}},
	} {
		if _, err := NormalizeSiteAdvanced(bad, true); kerrors.Reason(err) != reason {
			t.Fatal(reason, err)
		}
	}
	if _, err := NormalizeSiteAdvanced(&pb.SiteAdvanced{Hotlink: &pb.SiteHotlink{}}, true); kerrors.Reason(err) != "SITE_INVALID_HOTLINK" {
		t.Fatal("hotlink without mode", err)
	}
	if _, err := NormalizeSiteAdvanced(&pb.SiteAdvanced{ResponseHeaders: []*pb.SiteHeader{{Name: "X-A", Value: "$host"}}}, true); kerrors.Reason(err) != "SITE_INVALID_HEADER" {
		t.Fatal("response headers are literal", err)
	}
}

// R-PKG-12: root domains follow the public suffix list.
func TestM604SiteRootDomain(t *testing.T) {
	for in, want := range map[string]string{"www.example.com": "example.com", "*.a.example.co.uk": "example.co.uk",
		"example.com": "example.com", "img.example.com.cn": "example.com.cn"} {
		if got := SiteRootDomain(in); got != want {
			t.Fatal(in, got, want)
		}
	}
}

// M6-02 批量添加: one site per line, unreadable lines are reported by number.
func TestM602ParseSiteBatch(t *testing.T) {
	lines, err := ParseSiteBatch("# TEST ONLY\ndomain=a.test,b.test|ip=192.0.2.1\n\n domain = c.test | ip = 192.0.2.2:8080, 192.0.2.3 \ndomain=d.test\nip=192.0.2.4|domain=e.test\nfoo")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 5 || lines[0].Line != 2 || len(lines[0].Domains) != 2 || lines[0].Err != nil ||
		lines[1].Line != 4 || len(lines[1].Origins) != 2 || lines[1].Origins[0] != "192.0.2.2:8080" || lines[1].Err != nil ||
		lines[2].Err == nil || lines[3].Err != nil || lines[3].Domains[0] != "e.test" || lines[4].Err == nil {
		t.Fatalf("%+v", lines)
	}
	if _, err := ParseSiteBatch(" \n# only comments"); kerrors.Reason(err) != "SITE_INVALID_BATCH" {
		t.Fatal("empty batch", err)
	}
	if _, err := ParseSiteBatch(strings.Repeat("domain=a.test|ip=192.0.2.1\n", MaxSiteBatchLines+1)); err == nil {
		t.Fatal("over-long batch")
	}
}
