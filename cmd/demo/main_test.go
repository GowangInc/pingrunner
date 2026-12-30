package main

import (
	"encoding/json"
	"testing"

	"pingrunner/policy"
)

func TestFavoriteLatency(t *testing.T) {
	for _, phone := range []bool{true, false} {
		d := demo{s: policy.Session{Active: fixture(phone)}, phone: phone}
		run := func(op, value string) *view {
			_, err := d.do(request{Version: 1, Op: op, Revision: d.s.Generation, Value: value})
			if err != nil {
				t.Fatal(err)
			}
			return d.display(d.s.Active)
		}
		before := d.display(d.s.Active)
		v := run("latency", "")
		if v.Round != 1 || v.Leaders["US"] != "lax" || v.Leaders["HK"] != "hk4" || v.Examples[0].Server != "lax" || v.Examples[1].Server != "hk4" || v.Current.Server != before.Current.Server {
			t.Fatal("the two regional routes must follow the winners without moving a pin")
		}
		for i, s := range v.Servers {
			if s.Favorite != (s.Delay != before.Servers[i].Delay) {
				t.Fatal("the sample should update all and only the favorites")
			}
		}
		run("scenario", "offline:sea")
		v = run("latency", "")
		if v.Leaders["US"] != "lax" || v.Leaders["HK"] != "hk1" || v.Servers[0].Online {
			t.Fatal("a sample revived an outage or froze an unrelated region")
		}
		run("scenario", "offline:lax")
		v = run("latency", "")
		if v.Leaders["US"] != "" || !v.Examples[0].Blocked {
			t.Fatal("unavailable region gained a winner")
		}
		v = run("reset", "")
		if v.Round != 0 || v.Leaders["US"] != "sea" || v.Leaders["HK"] != "hk1" {
			t.Fatal("reset kept stale samples")
		}
		d.s.Active.Regions = map[string]bool{"JP": true, "GB": true}
		d.s.Active.Stars["sin"] = true
		v = run("latency", "")
		if v.Leaders["JP"] != "osa" || v.Leaders["GB"] != "lon" || v.Leaders["SG"] != "sin" || v.Leaders["US"] != "" {
			t.Fatal("manual-only, unchecked or unstarred entry displaced a favorite")
		}
	}
}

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
