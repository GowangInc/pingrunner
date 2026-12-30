package policy

import (
	"strings"
	"testing"
)

const exampleProfile = `proxies:
  - {name: 'US 02 | 2×', type: trojan, server: one.example, port: 443, password: 'X', skip-cert-verify: true}
  - {name: 'HK 01', type: anytls, server: two.example, port: 8443, password: 'Y', sni: two.example, udp: true}
proxy-groups:
  - {name: Auto, type: url-test, proxies: ['US 02 | 2×', 'HK 01'], url: https://test.example/health}
  - {name: Pick, type: select, proxies: [Auto, DIRECT]}
rules:
  - DOMAIN-SUFFIX,example.org,DIRECT
  - IP-CIDR6,2001:db8::/32,Pick,no-resolve
  - GEOIP,CN,DIRECT
  - MATCH,Pick
`

func TestInspect(t *testing.T) {
	read := func(data string) Inventory {
		inv, err := Inspect(strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return inv
	}
	inv := read(exampleProfile)
	if inv.Geographic != 1 || inv.NoResolve != 1 || inv.Skipped != 1 || inv.Servers[0].Exclusion == "" || !inv.Servers[1].Eligible || inv.Servers[1].Verified {
		t.Fatalf("incorrect inventory %+v", inv)
	}
	renamed := read(strings.ReplaceAll(exampleProfile, "HK 01", "Hong Kong 04"))
	if renamed.Servers[1].ID != inv.Servers[1].ID {
		t.Fatal("rename lost stable identity")
	}
	changed := read(strings.Replace(exampleProfile, "sni: two.example", "sni: other.example", 1))
	if changed.Servers[1].ID == inv.Servers[1].ID {
		t.Fatal("security change silently retained identity")
	}
	duplicate := read(strings.Replace(exampleProfile, "proxy-groups:", "  - {name: Copy, type: trojan, server: one.example, port: 443, password: 'Z', skip-cert-verify: true}\nproxy-groups:", 1))
	if duplicate.Collisions != 2 || duplicate.Servers[0].ID != "" || duplicate.Servers[2].Exclusion == "" {
		t.Fatal("ambiguous entry remained selectable")
	}
}

func TestRejectedProfiles(t *testing.T) {
	for _, v := range []string{"script: bad\n", "external-controller: bad\n", "proxy-providers: {}\n", "rules: []\n", "---\nproxies: []\n", "sniffer: {path: bad}\n", "dns: &a [a]\n", "dns: [*a]\n", "ipv6: " + strings.Repeat("[", 27) + "true" + strings.Repeat("]", 27) + "\n", strings.Repeat("x", MaxProfile+1)} {
		if _, err := Inspect(strings.NewReader(exampleProfile + v)); err != ErrProfile {
			t.Fatal("accepted unsafe profile")
		}
	}
	for _, pair := range [][2]string{{"port: 443", "port: 0"}, {"trojan", "unsupported"}, {"one.example", "127.0.0.1"}, {"one.example", "internal.ts.net"}, {"test.example", "localhost"}, {"MATCH,Pick", "MATCH,Missing"}, {"[Auto, DIRECT]", "[Pick, DIRECT]"}, {"udp: true", "exec: bad"}, {"udp: true", "udp: true, udp: false"}, {"no-resolve", "resolve"}, {"udp: true", "fingerprint: bad"}} {
		if _, err := Inspect(strings.NewReader(strings.ReplaceAll(exampleProfile, pair[0], pair[1]))); err != ErrProfile {
			t.Fatalf("accepted %s", pair[1])
		}
	}
}
