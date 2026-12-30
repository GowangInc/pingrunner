package main

import (
	"encoding/json"
	"testing"

	"pingrunner/policy"
)

func TestDemo(t *testing.T) {
	for _, phone := range []bool{true, false} {
		d := demo{s: policy.Session{Active: fixture(phone)}, phone: phone}
		for _, bad := range []string{`{"version":2,"op":"state"}`, `{"version":1,"op":"shell"}`, `{"version":1,"op":"state","url":"file:forbidden"}`, `{} {}`} {
			var r response
			if json.Unmarshal([]byte(d.handle(bad)), &r) != nil || r.Error == "" {
				t.Fatalf("unexpected acceptance: %s", bad)
			}
		}
		view := d.display(d.s.Active)
		if view.Examples[0].Server != "sea" || view.Examples[3].Via != policy.Private {
			t.Fatal("wrong first predictions")
		}
		p, err := d.do(request{Version: 1, Op: "preview", Edit: policy.Edit{Kind: "select", Value: "fav:sea"}})
		if err != nil || p.Proposed.Current.Server != "sea" {
			t.Fatal("missing selection preview")
		}
		if _, err = d.do(request{Version: 1, Op: "apply", ID: p.PreviewID}); err != nil {
			t.Fatal(err)
		}
		if _, err = d.do(request{Version: 1, Op: "scenario", Revision: 1, Value: "billing"}); err != nil {
			t.Fatal(err)
		}
		view = d.display(d.s.Active)
		if view.Servers[0].Favorite || !view.Current.Blocked || view.Examples[0].Server != "lax" || view.Examples[1].Server != "hk1" {
			t.Fatal("refresh failed to distinguish automatic and pinned choices")
		}
	}
}
