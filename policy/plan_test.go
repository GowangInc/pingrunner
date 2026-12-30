package policy

import (
	"net/netip"
	"testing"
)

func testPlan() Plan {
	return Plan{Preferences: Preferences{Mode: Smart, Enabled: true, Coverage: "proxy", Selection: "fav:a", Regions: map[string]bool{"US": true}, Stars: map[string]bool{}, Rules: []Rule{
		{Kind: "app", Match: "Editor", Via: "region:US"}, {Kind: "suffix", Match: "example.org", Via: Direct},
		{Kind: "suffix", Match: "dev.example.org", Via: "gateway"}, {Kind: "domain", Match: "api.dev.example.org", Via: Reject},
		{Kind: "domain", Match: "api.dev.example.org", App: "Editor", Via: Direct},
		{Kind: "cidr", Match: "203.0.113.0/24", Via: Direct}, {Kind: "cidr", Match: "203.0.113.128/25", Via: Reject},
	}}, Servers: []Server{{ID: "a", Region: "US", Online: true, Eligible: true, Verified: true, Delay: 120}},
		Network:  Network{Tailnet: true, Gateway: true, PrivateNames: []string{"team.example"}, PrivateRanges: []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}},
		Provider: []Rule{{Kind: "keyword", Match: "stream", Via: Direct}, {Kind: "suffix", Match: "stream.test", Via: Reject}, {Kind: "match", Via: Default}},
	}
}

func TestRouting(t *testing.T) {
	p := testPlan()
	for _, tc := range []struct {
		mode           Mode
		app, host, via string
	}{
		{Selective, "Editor", "a.net", "region:US"}, {Selective, "Other", "a.net", Direct}, {Selective, "", "a.net", Reject},
		{Smart, "Editor", "example.org", Direct}, {Smart, "Editor", "www.dev.example.org", "gateway"},
		{Smart, "Other", "api.dev.example.org", Reject}, {Smart, "Editor", "API.DEV.EXAMPLE.ORG.", Direct},
		{Smart, "", "api.dev.example.org", Reject}, {Smart, "Other", "badexample.org", "fav:a"},
		{Smart, "Other", "stream.test", Direct}, {Global, "Editor", "a.net", "fav:a"}, {Global, "Other", "example.org", Direct},
		{Global, "Other", "stream.test", "fav:a"}, {Selective, "Editor", "203.0.113.35", Direct},
		{Selective, "Editor", "203.0.113.192", Reject}, {Selective, "Editor", "::ffff:203.0.113.192", Reject},
		{Smart, "Editor", "https://example.org", Reject},
	} {
		p.Mode = tc.mode
		got := p.Explain(Flow{App: tc.app, Host: tc.host})
		if got.Via != tc.via || got.Blocked != (tc.via == Reject) {
			t.Errorf("%+v => %+v", tc, got)
		}
	}
	f := Flow{App: "Editor", Host: "a.net", Uncovered: true}
	if p.Explain(f).Via != "uncovered" {
		t.Fatal("ignored proxy bypass was presented as covered")
	}
	p.Coverage = "tun"
	if p.Explain(f).Server != "a" {
		t.Fatal("device coverage did not include app")
	}
	p.Servers[0].Online = false
	p.Mode = Global
	if !p.Explain(f).Blocked {
		t.Fatal("Global failed open")
	}
}

func TestPrivateBeforePublic(t *testing.T) {
	p := testPlan()
	for _, mode := range []Mode{Selective, Smart, Global} {
		p.Mode = mode
		for _, host := range []string{"peer", "media.ts.net", "media.beta.tailscale.net.", "service.team.example", "198.51.100.5", carrier.Addr().Next().String(), tail6.Addr().Next().String()} {
			f := Flow{Host: host, App: "Editor"}
			p.Network.Tailnet = true
			if p.Explain(f).Via != Private {
				t.Fatalf("%s: private path missed", host)
			}
			p.Network.Tailnet = false
			if !p.Explain(f).Blocked {
				t.Fatalf("%s: private leak", host)
			}
		}
		for _, host := range []string{"printer.local", "localhost", "::1", "127.0.0.1", "host.home.arpa"} {
			if got := p.Explain(Flow{App: "Editor", Host: host}); got.Via != Direct {
				t.Errorf("%s: %+v", host, got)
			}
		}
		if p.Explain(Flow{App: "Editor", Host: "news.example"}).Blocked {
			t.Fatal("tailnet outage broke independent traffic")
		}
	}
	p.Network.Tailnet = true
	p.Enabled = false
	if p.Explain(Flow{Host: "peer"}).Via != Private || !p.Explain(Flow{App: "Editor", Host: "a.net"}).Blocked {
		t.Fatal("subscription loss leaked or cut off private traffic")
	}
}
