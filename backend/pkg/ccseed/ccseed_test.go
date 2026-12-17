package ccseed

import "testing"

// §9.12: the nine built-in groups, in the documented order, all resolvable.
func TestM701BuiltinSeedHasNineGroups(t *testing.T) {
	s, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"LOOSE", "JS", "SHIELD5", "CLICK", "CLICK_SIMPLE", "SLIDE", "SLIDE_SIMPLE", "CAPTCHA", "ROTATE"}
	if len(s.Groups) != len(want) {
		t.Fatalf("%d groups", len(s.Groups))
	}
	for i, g := range s.Groups {
		if g.Code != want[i] || g.Sort != i+1 {
			t.Fatalf("group %d: %+v", i, g)
		}
	}
}

func TestM701SeedParseRejectsDanglingReference(t *testing.T) {
	_, err := Parse([]byte(`{"version":1,"matchers":[{"code":"A","name":"a","conditions":[]}],"filters":[],"groups":[{"code":"G","name":"g","sort":1,"rules":[{"matcher":"A","filter1":"X","action":"BLOCK","match_mode":"STOP"}]}]}`))
	if err == nil {
		t.Fatal("dangling filter accepted")
	}
}
