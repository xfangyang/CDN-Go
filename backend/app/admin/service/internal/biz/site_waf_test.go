package biz

import (
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
)

func okAllow() *pb.WafRule {
	return &pb.WafRule{Id: "a1", Name: "office", Enable: true, Action: "pass",
		MatcherGroups: []*pb.WafGroup{{Matcher: []*pb.WafCondition{{Field: "ip", Op: "in_cidr", Value: []string{"203.0.113.0/24"}}}}}}
}

// R-WAF-01 / §9.14: the tab keeps the switch, module modes, allow rules and automatic ban, and the
// selected libraries stay in the order given.
func TestRWAF01SiteWAFTabNormalizes(t *testing.T) {
	in := &pb.SiteWaf{Enabled: true, Modules: map[string]string{"sqli": "observe", "ssti": "disabled"}, LibraryIds: []uint64{9, 3},
		Allow: []*pb.WafRule{okAllow()}, AutoBanEnabled: true}
	s, ids, err := NormalizeSiteWAF(in)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Enabled || s.Modules["sqli"] != "observe" || len(ids) != 2 || ids[0] != 9 || ids[1] != 3 {
		t.Fatalf("%+v %v", s, ids)
	}
	if s.AutoBan == nil || s.AutoBan.WindowSeconds != 60 || s.AutoBan.Threshold != 20 || s.AutoBan.BanSeconds != 600 || !s.AutoBan.Enabled {
		t.Fatalf("auto ban defaults: %+v", s.AutoBan)
	}
	if len(s.Allow) != 1 || s.Allow[0].Action != "pass" {
		t.Fatalf("allow %+v", s.Allow)
	}
	dto := SiteWAFDTO(s, ids)
	if dto.GetLibraryIds()[0] != 9 || dto.GetModules()["ssti"] != "disabled" || dto.GetAutoBanThreshold() != 20 || len(dto.GetAllow()) != 1 {
		t.Fatalf("dto %+v", dto)
	}
	if SiteWAFDTO(SiteWAFSettings{}, nil) != nil {
		t.Fatal("an empty tab is absent")
	}
	if s2, ids2, err := NormalizeSiteWAF(nil); err != nil || !s2.Zero() || ids2 != nil {
		t.Fatal("no tab, nothing configured")
	}
}

func TestRWAF01SiteWAFTabRefusals(t *testing.T) {
	notPass := okAllow()
	notPass.Action = "protect"
	many := make([]*pb.WafRule, 0, 101)
	for i := 0; i < 101; i++ {
		rule := okAllow()
		rule.Id = ""
		many = append(many, rule)
	}
	manyLibs := make([]uint64, 0, WAFMaxSiteLibraries+1)
	for i := 1; i <= WAFMaxSiteLibraries+1; i++ {
		manyLibs = append(manyLibs, uint64(i))
	}
	for name, in := range map[string]*pb.SiteWaf{
		"unknown module":    {Modules: map[string]string{"nope": "protect"}},
		"unknown mode":      {Modules: map[string]string{"sqli": "block"}},
		"duplicate library": {LibraryIds: []uint64{4, 4}},
		"zero library":      {LibraryIds: []uint64{0}},
		"too many library":  {LibraryIds: manyLibs},
		"allow not pass":    {Allow: []*pb.WafRule{notPass}},
		"too many allow":    {Allow: many},
		"window too small":  {AutoBanEnabled: true, AutoBanWindowSeconds: 5},
		"threshold huge":    {AutoBanEnabled: true, AutoBanThreshold: 100001},
		"ban too long":      {AutoBanEnabled: true, AutoBanSeconds: 86401},
	} {
		if _, _, err := NormalizeSiteWAF(in); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

// R-WAF-02: a site is projected to the node only while its switch is on and its package still
// allows the WAF.
func TestRWAF02SiteWAFProjectionNeedsPackagePermission(t *testing.T) {
	s, ids, err := NormalizeSiteWAF(&pb.SiteWaf{Enabled: true, LibraryIds: []uint64{5}})
	if err != nil {
		t.Fatal(err)
	}
	policy := SiteWAFPolicy(s, ids, true)
	if policy == nil || len(policy.Libraries) != 1 || policy.Libraries[0] != "5" || policy.Validate() != nil {
		t.Fatalf("%+v", policy)
	}
	if SiteWAFPolicy(s, ids, false) != nil {
		t.Fatal("no package permission, no WAF")
	}
	off, _, _ := NormalizeSiteWAF(&pb.SiteWaf{Enabled: false, LibraryIds: []uint64{5}})
	if SiteWAFPolicy(off, ids, true) != nil {
		t.Fatal("switch off, no WAF")
	}
}
