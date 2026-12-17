package biz

import (
	"strings"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
)

func okSiteCC() *pb.SiteCC {
	return &pb.SiteCC{GroupId: 5, Crawler: "ALLOW", Whitelist: []string{"203.0.113.0/24"}, Blacklist: []string{"198.51.100.7"},
		BanSeconds: 600, WhitelistSeconds: 3600, BlockMode: "DROP", CookieDomain: "example.com",
		Exceptions: []*pb.SiteCCException{{Name: "API", Action: "ALLOW",
			Conditions: []*pb.CcCondition{{Field: "uri_path", Op: "prefix", Values: []string{"/api/"}}}}}}
}

// R-CC-01 / M7-05: the CC tab keeps what was entered and the group references apart.
func TestM705NormalizeSiteCCAcceptsAWellFormedTab(t *testing.T) {
	in := okSiteCC()
	in.SwitchEnabled, in.SwitchQps, in.SwitchGroupId = true, 300, 9
	settings, refs, err := NormalizeSiteCC(in)
	if err != nil {
		t.Fatal(err)
	}
	if refs.Group != 5 || refs.SwitchGroup != 9 || settings.SwitchQPS != 300 || len(settings.Exceptions) != 1 || settings.Crawler != "ALLOW" {
		t.Fatalf("settings %+v refs %+v", settings, refs)
	}
	back := SiteCCDTO(settings, refs)
	if back.GroupId != 5 || back.SwitchGroupId != 9 || back.Exceptions[0].Conditions[0].Field != "uri_path" || back.BanSeconds != 600 {
		t.Fatalf("round trip %+v", back)
	}
}

func TestM705NoGroupMeansNoCC(t *testing.T) { // §9.12: nothing to act on without a group
	settings, refs, err := NormalizeSiteCC(&pb.SiteCC{Crawler: "BLOCK", Blacklist: []string{"203.0.113.1"}})
	if err != nil || refs.Group != 0 || settings.Crawler != "" || len(settings.Blacklist) != 0 {
		t.Fatalf("%+v %+v %v", settings, refs, err)
	}
	if SiteCCDTO(settings, refs) != nil {
		t.Fatal("no tab to show")
	}
	if _, _, err = NormalizeSiteCC(nil); err != nil {
		t.Fatal(err)
	}
}

func TestM705NormalizeSiteCCRefusesBadInput(t *testing.T) { // R-CC-03, R-CC-04, §9.12
	cases := map[string]func(*pb.SiteCC){
		"switch without group": func(c *pb.SiteCC) { c.SwitchEnabled, c.SwitchQps = true, 10 },
		"switch rate zero":     func(c *pb.SiteCC) { c.SwitchEnabled, c.SwitchGroupId = true, 9 },
		"crawler":              func(c *pb.SiteCC) { c.Crawler = "LOG" },
		"block mode":           func(c *pb.SiteCC) { c.BlockMode = "IPSET" },
		"ban too long":         func(c *pb.SiteCC) { c.BanSeconds = 2_592_001 },
		"whitelist too short":  func(c *pb.SiteCC) { c.WhitelistSeconds = 599 },
		"cookie domain":        func(c *pb.SiteCC) { c.CookieDomain = "com" },
		"bad address":          func(c *pb.SiteCC) { c.Blacklist = []string{"198.51.100.7/99"} },
		"duplicate address":    func(c *pb.SiteCC) { c.Whitelist = []string{"203.0.113.1", "203.0.113.1"} },
		"exception action":     func(c *pb.SiteCC) { c.Exceptions[0].Action = "LOG" },
		"exception no match":   func(c *pb.SiteCC) { c.Exceptions[0].Conditions = nil },
		"exception bad field":  func(c *pb.SiteCC) { c.Exceptions[0].Conditions[0].Field = "nope" },
		"exception name":       func(c *pb.SiteCC) { c.Exceptions[0].Name = strings.Repeat("长", 65) },
	}
	for name, mutate := range cases {
		in := okSiteCC()
		mutate(in)
		if _, _, err := NormalizeSiteCC(in); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	tooMany := okSiteCC()
	for i := 0; i < 101; i++ {
		tooMany.Exceptions = append(tooMany.Exceptions, tooMany.Exceptions[0])
	}
	if _, _, err := NormalizeSiteCC(tooMany); err == nil {
		t.Error("more than 100 exceptions must be refused")
	}
}

func TestM705ChallengeExceptionsAreAccepted(t *testing.T) { // §9.12: 放行、拉黑、5 秒盾等
	for _, action := range SiteCCChallengeActions {
		in := okSiteCC()
		in.Exceptions[0].Action = action
		if _, _, err := NormalizeSiteCC(in); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}
