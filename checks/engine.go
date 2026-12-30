// Package checks runs only synthetic traffic. Configurations and ephemeral TLS
// credentials stay in memory. This is not a compiler for arbitrary profiles.
package checks

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/netip"
	"strings"
	"time"

	"pingrunner/policy"
)

const (
	local        = "127.0.0.1"
	clientPort   = 9363
	observerPort = 9366
	dnsPort      = 9367
	identity     = "fixture.example"
)

type obj = map[string]any

type credentials struct {
	cert, key, leaf, spki, pass string
}

func ephemeral(addresses ...net.IP) (credentials, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return credentials{}, err
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: identity}, DNSNames: []string{identity}, IPAddresses: addresses,
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return credentials{}, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return credentials{}, err
	}
	pub, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return credentials{}, err
	}
	leaf, spki := sha256.Sum256(der), sha256.Sum256(pub)
	return credentials{
		cert: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		key:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})),
		leaf: hex.EncodeToString(leaf[:]), spki: base64.StdEncoding.EncodeToString(spki[:]), pass: rand.Text(),
	}, nil
}

var endpoints = []struct {
	kind, sink string
	port       int
}{{"trojan", "127.0.0.2", 9364}, {"anytls", "127.0.0.3", 9365}}

func (c credentials) server(listen string) ([]byte, error) {
	var inbounds, rules []obj
	hosts := obj{}
	for _, e := range endpoints {
		inbounds = append(inbounds, obj{"type": e.kind, "tag": e.kind, "listen": listen, "listen_port": e.port,
			"users": []obj{{"name": "test", "password": c.pass}}, "tls": obj{"enabled": true, "certificate": c.cert, "key": c.key}})
		// A Trojan association can name a host while each datagram carries
		// its IP. Connect only to this sink and return a numeric UDP source.
		name := e.kind + ".fixture.example"
		hosts[name] = e.sink
		rules = append(rules,
			obj{"inbound": e.kind, "network": "udp", "domain_suffix": "example", "port": observerPort, "action": "route", "outbound": "sink", "override_address": name, "udp_connect": true, "udp_disable_domain_unmapping": true},
			obj{"inbound": e.kind, "port": observerPort, "action": "route", "outbound": "sink", "override_address": e.sink, "udp_connect": true})
	}
	return json.Marshal(obj{"log": obj{"disabled": true}, "inbounds": inbounds, "outbounds": []obj{{"type": "direct", "tag": "sink"}},
		"dns":   obj{"servers": []obj{{"type": "hosts", "tag": "sinks", "predefined": hosts}}, "strategy": "ipv4_only"},
		"route": obj{"default_domain_resolver": "sinks", "rules": append(rules, obj{"action": "reject"})}})
}

func plan(mode policy.Mode) policy.Plan {
	return policy.Plan{Preferences: policy.Preferences{Mode: mode, Enabled: true, Selection: "fav:anytls", Regions: map[string]bool{"US": true, "HK": true}, Rules: []policy.Rule{
		{Kind: "domain", Match: "direct.example", Via: policy.Direct},
		{Kind: "domain", Match: "pin.example", Via: "region:US"},
		{Kind: "domain", Match: "refused.example", Via: policy.Reject},
		{Kind: "domain", Match: "doubled.example", Via: "fav:doubled"},
	}}, Servers: []policy.Server{
		{ID: "trojan", Region: "US", Eligible: true, Verified: true, Online: true, Delay: 20},
		{ID: "anytls", Region: "HK", Eligible: true, Verified: true, Online: true, Delay: 12},
		{ID: "doubled", Region: "US", Eligible: true, Verified: true, Online: true, Delay: 1, Rate: "2", Exclusion: "2×"},
	}, Network: policy.Network{PrivateNames: []string{"team.example"}, PrivateRanges: []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}},
		Provider: []policy.Rule{
			{Kind: "cidr", Match: "192.0.2.0/24", Via: "server:trojan", NoResolve: true},
			{Kind: "cidr", Match: "2001:db8::/32", Via: "server:anytls", NoResolve: true},
			{Kind: "domain", Match: "live.video.example", Via: "server:anytls"},
			{Kind: "suffix", Match: "video.example", Via: "server:trojan"},
			{Kind: "keyword", Match: "stream", Via: "server:trojan"},
			{Kind: "match", Via: policy.Default},
		}}
}

func path(d policy.Decision) string {
	if d.Server != "" {
		return d.Server
	}
	return d.Via
}

// Only the specific test policy is translatable. Do not silently broaden the
// matching surface if a new rule kind or application binding is added.
func wireRules(p policy.Plan) ([]policy.Rule, error) {
	rules := []policy.Rule{{Kind: "suffix", Match: "ts.net", Via: policy.Reject}, {Kind: "domain", Match: "peer", Via: policy.Reject},
		{Kind: "cidr", Match: "127.0.0.1/32", NoResolve: true, Via: policy.Direct}}
	for _, name := range p.Network.PrivateNames {
		rules = append(rules, policy.Rule{Kind: "suffix", Match: name, Via: policy.Reject})
	}
	for _, prefix := range p.Network.PrivateRanges {
		rules = append(rules, policy.Rule{Kind: "cidr", Match: prefix.String(), NoResolve: true, Via: policy.Reject})
	}
	for _, r := range p.Rules {
		if r.Kind != "domain" || r.App != "" {
			return nil, errors.New("unsupported personal fixture rule")
		}
		if p.Mode != policy.Global || r.Via == policy.Direct || r.Via == policy.Reject {
			rules = append(rules, r)
		}
	}
	switch p.Mode {
	case policy.Smart:
		rules = append(rules, p.Provider...)
	case policy.Selective:
		rules = append(rules, policy.Rule{Kind: "match", Via: policy.Direct})
	case policy.Global:
		rules = append(rules, policy.Rule{Kind: "match", Via: policy.Default})
	default:
		return nil, errors.New("unknown mode")
	}
	for i, r := range rules {
		if r.App != "" || r.Kind == "cidr" && !r.NoResolve {
			return nil, errors.New("unsupported binding or resolver")
		}
		rules[i].Via = path(p.Resolve(r.Via, ""))
	}
	return rules, nil
}

func (c credentials) client(engine string, p policy.Plan, trust string) ([]byte, error) {
	rules, err := wireRules(p)
	if err != nil {
		return nil, err
	}
	var proxies []obj
	for _, e := range endpoints {
		proxy := obj{"type": e.kind, "server": local, "password": c.pass}
		if engine == "mihomo" {
			proxy["name"], proxy["port"], proxy["sni"], proxy["udp"] = e.kind, e.port, identity, true
			if trust == "valid" {
				proxy["fingerprint"] = c.leaf
			} else if trust == "mismatch" {
				proxy["fingerprint"] = strings.Repeat("ab", 32)
			}
		} else {
			tls := obj{"enabled": true, "server_name": identity}
			if trust == "valid" {
				tls["certificate_public_key_sha256"] = c.spki
			} else if trust == "mismatch" {
				tls["certificate_public_key_sha256"] = base64.StdEncoding.EncodeToString(make([]byte, 32))
			}
			proxy["tag"], proxy["server_port"], proxy["tls"] = e.kind, e.port, tls
		}
		proxies = append(proxies, proxy)
	}
	if engine == "mihomo" {
		var list []string
		for _, r := range rules {
			kind := map[string]string{"domain": "DOMAIN", "suffix": "DOMAIN-SUFFIX", "keyword": "DOMAIN-KEYWORD", "cidr": "IP-CIDR", "match": "MATCH"}[r.Kind]
			if kind == "" {
				return nil, errors.New("unsupported Mihomo rule")
			}
			if r.Kind == "cidr" && strings.Contains(r.Match, ":") {
				kind = "IP-CIDR6"
			}
			via := r.Via
			if via == policy.Direct || via == policy.Reject {
				via = strings.ToUpper(via)
			}
			if r.Kind != "match" {
				kind += "," + r.Match
			}
			line := kind + "," + via
			if r.NoResolve {
				line += ",no-resolve"
			}
			list = append(list, line)
		}
		return json.Marshal(obj{"mixed-port": clientPort, "allow-lan": false, "bind-address": local, "mode": "rule", "log-level": "silent", "ipv6": false,
			"profile": obj{"store-selected": false}, "dns": obj{"enable": true, "ipv6": false, "use-hosts": false, "use-system-hosts": false, "enhanced-mode": "redir-host", "nameserver": []string{"udp://127.0.0.1:9367"}, "default-nameserver": []string{local}},
			"proxies": proxies, "rules": list})
	}
	var list []obj
	for _, r := range rules {
		rule := obj{"action": "route", "outbound": r.Via}
		if r.Via == policy.Reject {
			rule = obj{"action": "reject"}
		}
		if r.Kind != "match" {
			key := map[string]string{"domain": "domain", "suffix": "domain_suffix", "keyword": "domain_keyword", "cidr": "ip_cidr"}[r.Kind]
			if key == "" {
				return nil, errors.New("unsupported sing-box rule")
			}
			rule[key] = r.Match
		}
		list = append(list, rule)
	}
	// Never expose a general proxy: only the fixture's port and addresses can
	// leave the local client. DNS points to the synthetic observer, even on Android.
	fence := []obj{{"port": observerPort, "invert": true, "action": "reject"}, {"action": "reject", "invert": true, "domain_suffix": []string{"example", "ts.net"}, "domain": "peer", "ip_cidr": []string{"127.0.0.1/32", "192.0.2.0/24", "198.51.100.0/24", "2001:db8::/32"}}}
	if p.Mode == policy.Selective {
		// Documentation addresses have no direct destination in this lab.
		fence = append(fence, obj{"ip_cidr": []string{"192.0.2.0/24", "2001:db8::/32"}, "action": "reject"})
	}
	return json.Marshal(obj{"log": obj{"disabled": true}, "dns": obj{"servers": []obj{{"type": "udp", "tag": "observer", "server": local, "server_port": dnsPort}}, "strategy": "ipv4_only"},
		"inbounds": []obj{{"type": "mixed", "listen": local, "listen_port": clientPort}}, "outbounds": append(proxies, obj{"type": "direct", "tag": "direct"}),
		"route": obj{"default_domain_resolver": "observer", "rules": append(fence, list...)}})
}
