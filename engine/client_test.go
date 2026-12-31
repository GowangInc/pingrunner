//go:build pingrunner

package engine

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"pingrunner/policy"
)

func invoke(t *testing.T, c *Client, q request, ok bool) response {
	t.Helper()
	q.Version = 1
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	var r response
	if json.Unmarshal([]byte(c.Request(string(b))), &r) != nil || r.Version != 1 || r.State == nil || (r.Error == "") != ok {
		t.Fatalf("unexpected %s result: %s", q.Op, r.Error)
	}
	return r
}

func fixture() (string, string) {
	value := rand.Text()
	return strings.ReplaceAll(`proxies:
  - {name: US East, type: trojan, server: east.example, port: 443, password: 'X'}
  - {name: US West, type: anytls, server: west.example, port: 443, password: 'X'}
  - {name: HK Bay, type: trojan, server: bay.example, port: 443, password: 'X'}
  - {name: HK Extra 2×, type: anytls, server: extra.example, port: 443, password: 'X'}
proxy-groups:
  - {name: Speed, type: url-test, proxies: [US East, US West, HK Bay, HK Extra 2×], url: https://check.example/}
rules:
  - IP-CIDR,192.0.2.0/24,DIRECT,no-resolve
  - GEOIP,CN,DIRECT
  - MATCH,Speed
`, "'X'", "'"+value+"'"), value
}

func TestPrivateSnapshot(t *testing.T) {
	text, credential := fixture()
	secret := make([]byte, 32)
	rand.Read(secret)
	unlock := request{Op: "unlock", Payload: base64.StdEncoding.EncodeToString(secret)}
	c := New(false)
	defer c.Close()
	invoke(t, c, unlock, true)
	r := invoke(t, c, request{Op: "file", Payload: base64.StdEncoding.EncodeToString([]byte(text))}, true)
	if r.State.Running || !r.State.Persistent || len(r.State.Servers) != 4 || r.State.Servers[3].Favorite || !r.State.Servers[2].Favorite {
		t.Fatal("import activated routing or lost billing policy")
	}
	bad := invoke(t, c, request{Op: "file", Payload: "!"}, false)
	if bad.Revision != r.Revision || bad.State.Current != r.State.Current {
		t.Fatal("failed replacement lost saved profile")
	}
	withUser := url.URL{Scheme: "https", Host: "host.example", User: url.User("example")}
	for _, link := range []string{"http://file.example/", "https://localhost/", "https://ts.net/", "https://[::1]/", withUser.String()} {
		if validLink(link) {
			t.Fatal("unsafe refresh link accepted")
		}
	}
	p := invoke(t, c, request{Op: "preview", Revision: r.Revision, Edit: policy.Edit{Kind: "mode", Value: "Smart"}}, true)
	if p.Proposed.Mode != policy.Smart || p.State.Mode != policy.Global {
		t.Fatal("preview mutated routing")
	}
	r = invoke(t, c, request{Op: "apply", Revision: p.Revision, ID: p.PreviewID}, true)
	style := invoke(t, c, request{Op: "appearance"}, true)
	if !style.State.Classic || style.Revision != r.Revision || style.State.Current != r.State.Current {
		t.Fatal("appearance switch failed or changed routing")
	}
	sealed, err := base64.StdEncoding.DecodeString(r.Save)
	if err != nil || len(sealed) == 0 {
		t.Fatal("missing snapshot")
	}
	view, _ := json.Marshal(r)
	for _, s := range []string{credential, "east.example", base64.StdEncoding.EncodeToString([]byte(text))} {
		if strings.Contains(string(view), s) || strings.Contains(string(sealed), s) {
			t.Fatal("private profile crossed display/storage boundary")
		}
	}
	d := New(false)
	defer d.Close()
	invoke(t, d, unlock, true)
	sealed[len(sealed)-1] ^= 1
	invoke(t, d, request{Op: "restore", Payload: base64.StdEncoding.EncodeToString(sealed)}, false)
	restored := invoke(t, d, request{Op: "restore", Payload: style.Save}, true)
	if !restored.State.Classic || restored.State.Running || restored.State.Mode != policy.Smart || restored.State.Selection != r.State.Selection || restored.State.LastTest != 0 {
		t.Fatal("restart lost preferences or resumed stale state")
	}
	lookups := 0
	decide := d.session.Active.Decide(policy.Flow{Host: "site.example"}, func(string) netip.Addr { lookups++; return netip.MustParseAddr("192.0.2.20") }, func(a netip.Addr) bool { return country().Contains(a) })
	if lookups != 1 || decide.Server != r.State.Servers[0].ID {
		t.Fatal("later GEOIP lookup changed an earlier no-resolve decision")
	}
	if !invoke(t, d, request{Op: "file", Payload: base64.StdEncoding.EncodeToString([]byte(text))}, true).State.Classic {
		t.Fatal("profile replacement lost appearance")
	}
	if invoke(t, d, request{Op: "appearance"}, true).State.Classic {
		t.Fatal("could not return to Belter")
	}
}

func TestSelectedServerCheck(t *testing.T) {
	text, _ := fixture()
	c := New(false)
	defer c.Close()
	r := invoke(t, c, request{Op: "file", Payload: base64.StdEncoding.EncodeToString([]byte(text))}, true)
	pin := r.State.Current.Server
	// A passing neighbor must not make a failed pin startable.
	for _, step := range []struct{ index, delay int }{{1, 14}, {0, 0}, {0, 35}} {
		ctx, cancel := context.WithCancel(context.Background())
		c.round++
		c.testCancel = cancel
		c.runTest(ctx, c.round, c.pool, []int{step.index}, func(context.Context, *pool, string) int { return step.delay })
		cancel()
		before := r.Revision
		r = invoke(t, c, request{Op: "state"}, true)
		v := r.State
		if r.Revision != before+1 || v.Testing || v.Running || v.Selection != "fav:"+pin || v.Servers[1].Delay != 14 {
			t.Fatal("single check changed the selection, listener or unrelated results")
		}
		if step.index == 0 && step.delay == 0 {
			if !v.Current.Blocked || v.Current.Server != "" || v.Leaders["US"] != v.Servers[1].ID {
				t.Fatal("failed pin silently followed its regional winner")
			}
			invoke(t, c, request{Op: "start"}, false)
		} else if v.Current.Server != pin || v.Servers[step.index].Delay != step.delay {
			t.Fatal("successful retest did not restore the pinned route")
		}
	}
}

func TestRegionalColdStart(t *testing.T) {
	text, _ := fixture()
	c := New(false)
	defer c.Close()
	r := invoke(t, c, request{Op: "file", Payload: base64.StdEncoding.EncodeToString([]byte(text))}, true)
	ids := r.State.Servers
	preview := invoke(t, c, request{Op: "preview", Revision: r.Revision, Edit: policy.Edit{Kind: "select", Value: "region:HK"}}, true)
	invoke(t, c, request{Op: "apply", Revision: preview.Revision, ID: preview.PreviewID}, true)
	v := invoke(t, c, request{Op: "state"}, true).State
	if v.Current.Blocked || v.Current.Server != ids[2].ID || v.Selection != "region:HK" || v.Testing || v.Leaders["HK"] != "" {
		t.Fatal("cold regional default must be ready without claiming a measured winner")
	}
	if !c.session.Active.Resolve("region:HK", "").Blocked {
		t.Fatal("an untested default leaked into an explicit regional rule")
	}
	if targets := testTargets(c.session.Active, "region:HK"); len(targets) != 1 || c.session.Active.Servers[targets[0]].ID != ids[2].ID {
		t.Fatal("regional test picked the wrong favorites")
	}
	if targets := testTargets(c.session.Active, ""); len(targets) != 3 {
		t.Fatal("full favorites test changed scope")
	}
	if err := c.beginTest("region:XX"); err == nil || !strings.Contains(err.Error(), "No favorites in XX") {
		t.Fatal("empty region was not reported")
	}
	run := func(delays map[string]int) *view {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c.round++
		c.testCancel = cancel
		c.runTest(ctx, c.round, c.pool, testTargets(c.session.Active, "region:HK"), func(_ context.Context, _ *pool, id string) int { return delays[id] })
		return invoke(t, c, request{Op: "state"}, true).State
	}
	if v = run(nil); !v.Current.Blocked || v.Selection != "region:HK" || v.Leaders["HK"] != "" {
		t.Fatal("a failed regional check started routing or dropped the group")
	}
	invoke(t, c, request{Op: "start"}, false)
	if v = run(map[string]int{ids[2].ID: 9}); v.Current.Blocked || v.Current.Server != ids[2].ID || v.Selection != "region:HK" {
		t.Fatal("the fresh regional winner did not become startable")
	}
}
func TestRegionalChecks(t *testing.T) {
	text, _ := fixture()
	c := New(true)
	defer c.Close()
	r := invoke(t, c, request{Op: "file", Payload: base64.StdEncoding.EncodeToString([]byte(text))}, true)
	invoke(t, c, request{Op: "start"}, false)
	invoke(t, c, request{Op: "verge"}, false)
	invoke(t, c, request{Op: "auto"}, true)
	if invoke(t, c, request{Op: "state"}, true).State.Testing {
		t.Fatal("automatic test used metered data")
	}
	invoke(t, c, request{Op: "auto"}, true)
	ids := r.State.Servers
	preview := invoke(t, c, request{Op: "preview", Revision: r.Revision, Edit: policy.Edit{Kind: "select", Value: "region:US"}}, true)
	run := func(delays map[string]int) *view {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c.round++
		c.testCancel = cancel
		c.runTest(ctx, c.round, c.pool, []int{0, 1, 2}, func(_ context.Context, _ *pool, id string) int { return delays[id] })
		return invoke(t, c, request{Op: "state"}, true).State
	}
	v := run(map[string]int{ids[0].ID: 41, ids[1].ID: 12, ids[2].ID: 7})
	if v.Leaders["US"] != ids[1].ID || v.Leaders["HK"] != ids[2].ID || v.Current.Server != ids[0].ID || v.Testing {
		t.Fatal("regional leader changed the pin or crossed regions")
	}
	stale := invoke(t, c, request{Op: "apply", Revision: preview.Revision, ID: preview.PreviewID}, false)
	p := invoke(t, c, request{Op: "preview", Revision: stale.Revision, Edit: policy.Edit{Kind: "select", Value: "region:US"}}, true)
	invoke(t, c, request{Op: "apply", Revision: p.Revision, ID: p.PreviewID}, true)
	if v = run(map[string]int{ids[2].ID: 7}); !v.Current.Blocked || v.Leaders["US"] != "" {
		t.Fatal("unavailable region escaped to a different country")
	}
	if v = run(nil); !v.Current.Blocked || time.Until(c.nextTest) < 9*time.Minute {
		t.Fatal("total failure did not back off")
	}
	if v = run(map[string]int{ids[0].ID: 8}); v.Current.Server != ids[0].ID {
		t.Fatal("automatic region did not recover")
	}
	if err := c.install(snapshot{Profile: []byte(strings.ReplaceAll(text, "US East", "US East 2×"))}, "refresh"); err != nil {
		t.Fatal(err)
	}
	if v = invoke(t, c, request{Op: "state"}, true).State; !v.Current.Blocked || v.Servers[0].Favorite {
		t.Fatal("refresh reused a doubled server")
	}
}
