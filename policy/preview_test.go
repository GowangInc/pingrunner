package policy

import (
	"slices"
	"testing"
)

func TestLiveVetoAndUndo(t *testing.T) {
	s := Session{Active: testPlan()}
	p, id, err := s.Preview(0, Edit{Kind: "mode", Value: "Global"})
	if err != nil || p.Mode != Global || s.Active.Mode != Smart {
		t.Fatal("preview affected active state")
	}
	if err = s.Apply(id); err != nil || s.Apply(id) != ErrStale {
		t.Fatal("apply was not single use")
	}
	_, pending, err := s.Preview(1, Edit{Kind: "coverage", Value: "tun"})
	if err != nil {
		t.Fatal(err)
	}
	servers := slices.Clone(s.Active.Servers)
	servers[0].Rate, servers[0].Exclusion = Billing("US | 2×", "")
	s.Update(servers, s.Active.Network)
	if s.Apply(pending) != ErrStale || !s.Active.Resolve(Default, "").Blocked {
		t.Fatal("new billing did not block a pending revision")
	}
	if _, _, err := s.Preview(2, Edit{Kind: "star", Value: "a"}); err == nil {
		t.Fatal("manual star admitted doubled node")
	}
	_, undo, err := s.Preview(2, Edit{Kind: "undo"})
	if err != nil || s.Apply(undo) != nil || s.Active.Mode != Smart || !s.Active.Resolve(Default, "").Blocked || s.Active.Favorite(servers[0]) {
		t.Fatal("undo bypassed billing")
	}
	if s.Active.Explain(Flow{Host: "example.org", App: "Editor"}).Via != Direct {
		t.Fatal("unrelated direct traffic blocked")
	}
}

func TestRuleEdits(t *testing.T) {
	s := Session{Active: testPlan()}
	if _, _, err := s.Preview(0, Edit{Kind: "rule", Rule: Rule{Kind: "app", Match: "Editor", Via: Direct}}); err != ErrConflict {
		t.Fatal("allowed duplicate app override")
	}
	for _, invalid := range []Rule{{Kind: "domain", Match: "*.example"}, {Kind: "app", Match: ""}, {Kind: "cidr", Match: "203.0.113.4/24"}, {Kind: "app", Match: "/path/to/app"}} {
		if _, err := Normalize(invalid); err == nil {
			t.Fatalf("invalid input %+v was accepted", invalid)
		}
	}
	i := 0
	_, id, err := s.Preview(0, Edit{Kind: "remove", Index: &i})
	if err != nil {
		t.Fatal(err)
	}
	s.Cancel()
	if s.Apply(id) != ErrStale || s.Active.Rules[0].Match != "Editor" {
		t.Fatal("canceled edit affected a rule")
	}
	_, id, err = s.Preview(0, Edit{Kind: "rule", Rule: Rule{Kind: "domain", Match: "NEWS.Example.", Via: Direct}})
	if err != nil || s.Apply(id) != nil || s.Active.Explain(Flow{Host: "news.example", App: "Editor"}).Via != Direct {
		t.Fatal("destination override did not win")
	}
}
