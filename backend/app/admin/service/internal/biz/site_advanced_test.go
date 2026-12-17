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
		Hotlink:    &pb.SiteHotlink{Mode: pb.SiteHotlinkMode_SITE_HOTLINK_MODE_DENY, Domains: []string{" Evil.Test.Invalid. ", "evil.test.invalid"}},
		Redirects:  []*pb.SiteRedirect{{Host: "Old.Test.Invalid", Pattern: "^/a", Target: " https://new.test.invalid ", Code: 302, KeepPath: true}},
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

// M6-03 A3 / §9.9 Gzip、上传限制、跨域与访问日志: normalised, validated and
// round-tripped through the DTO.
func TestM603NormalizeSiteTransfer(t *testing.T) {
	in := &pb.SiteAdvanced{Gzip: &pb.SiteGzip{Types: []string{" Text/CSS ", "text/html", "text/css"}}, UploadLimitMb: 50,
		Cors:      &pb.SiteCors{Origins: []string{"https://App.Test.Invalid/"}, Headers: []string{"X-Token"}, MaxAge: 600},
		AccessLog: &pb.SiteAccessLog{RequestHeaders: true}}
	out, err := NormalizeSiteAdvanced(in, false)
	if err != nil || out.Gzip == nil || len(out.Gzip.Types) != 1 || out.Gzip.Types[0] != "text/css" || out.UploadLimitMB != 50 {
		t.Fatal("transfer", out, err)
	}
	if out.CORS.Origins[0] != "https://app.test.invalid" || strings.Join(out.CORS.Methods, ",") != "GET,HEAD,POST" || SiteAdvancedIsEmpty(out) {
		t.Fatal("cors defaults", out.CORS)
	}
	dto := SiteAdvancedDTO(out)
	if dto.GetGzip().GetTypes()[0] != "text/css" || dto.GetUploadLimitMb() != 50 || dto.GetCors().GetMaxAge() != 600 {
		t.Fatal("dto", dto)
	}
	only := &pb.SiteAdvanced{Gzip: &pb.SiteGzip{Types: []string{"text/html"}}}
	if out, err = NormalizeSiteAdvanced(only, false); err != nil || out.Gzip.Types[0] != "text/plain" {
		t.Fatal("html-only gzip falls back to text/plain", out.Gzip, err)
	}
	for name, bad := range map[string]*pb.SiteAdvanced{
		"upload":      {UploadLimitMb: 20000},
		"origin":      {Cors: &pb.SiteCors{Origins: []string{"https://a.test.invalid/path"}}},
		"credentials": {Cors: &pb.SiteCors{Origins: []string{"*"}, Credentials: true}},
		"method":      {Cors: &pb.SiteCors{Origins: []string{"*"}, Methods: []string{"TRACE"}}},
		"mime":        {Gzip: &pb.SiteGzip{Types: []string{"not a type"}}},
	} {
		if _, err := NormalizeSiteAdvanced(bad, false); kerrors.Reason(err) != "SITE_INVALID_TRANSFER" {
			t.Fatal(name, err)
		}
	}

	l, err := NormalizeSiteAccessLog(in)
	if err != nil || !l.RequestHeaders || l.RequestBodyLimitKiB != 4 || !SiteAccessLogDTO(l).GetRequestHeaders() {
		t.Fatal("access log", l, err)
	}
	if l, err = NormalizeSiteAccessLog(&pb.SiteAdvanced{AccessLog: &pb.SiteAccessLog{}}); l != nil || err != nil {
		t.Fatal("all-off log stays nil", l, err)
	}
	if _, err = NormalizeSiteAccessLog(&pb.SiteAdvanced{AccessLog: &pb.SiteAccessLog{RequestBody: true, RequestBodyLimitKib: 999}}); kerrors.Reason(err) != "SITE_INVALID_ACCESS_LOG" {
		t.Fatal("body limit", err)
	}
}
