//go:build pingrunner && integration && linux

package checks

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"
	"pingrunner/engine"
	"pingrunner/policy"
)

// The documentation address exists only on this test namespace's loopback.
// Use the production HTTPS importer, public-address check and relay dials.
func TestPingrunner(t *testing.T) {
	interfaces, err := net.Interfaces()
	if err != nil || len(interfaces) != 1 || interfaces[0].Flags&net.FlagLoopback == 0 {
		t.Fatal("run make app-check in a loopback-only namespace")
	}
	const ip = "192.0.2.10"
	creds, err := ephemeral(net.ParseIP(ip))
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair([]byte(creds.cert), []byte(creds.key))
	if err != nil {
		t.Fatal("fixture identity")
	}
	trust := filepath.Join(t.TempDir(), "public.crt")
	if err = os.WriteFile(trust, []byte(creds.cert), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", trust)
	profile := fmt.Sprintf(`proxies:
  - {name: US East, type: trojan, server: %s, port: 9364, password: '%s', sni: %s, fingerprint: '%s', udp: true}
  - {name: HK Bay, type: anytls, server: %s, port: 9365, password: '%s', sni: %s, fingerprint: '%s', udp: true, client-fingerprint: chrome}
proxy-groups:
  - {name: Auto, type: url-test, url: https://health.example/, proxies: [US East, HK Bay]}
  - {name: Pick, type: select, proxies: [Auto, DIRECT]}
rules:
  - DOMAIN,deny.example,REJECT
  - DOMAIN-SUFFIX,bay.example,HK Bay
  - MATCH,Pick
`, ip, creds.pass, identity, creds.leaf, ip, creds.pass, identity, creds.leaf)
	ln, err := net.Listen("tcp4", addr(ip, dnsPort))
	if err != nil {
		t.Fatal(err)
	}
	var renewal atomic.Int32
	var redirects atomic.Int32
	sub := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/profile" {
			redirects.Add(1)
			w.WriteHeader(404)
			return
		}
		switch renewal.Load() {
		case 1:
			http.Redirect(w, r, "/alternate", http.StatusFound)
			return
		case 2:
			fmt.Fprint(w, "invalid")
			return
		case 3:
			w.Header().Set("Subscription-Userinfo", "expire=1")
		default:
			w.Header().Set("Subscription-Userinfo", fmt.Sprintf("expire=%d", time.Now().Add(time.Hour).Unix()))
		}
		fmt.Fprint(w, profile)
	})}
	go sub.Serve(tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}}))
	defer sub.Close()
	var o observer
	defer o.close()
	if err = o.listen(local, policy.Direct); err != nil {
		t.Fatal(err)
	}
	if err = o.listen(ip, policy.Direct); err != nil {
		t.Fatal(err)
	}
	for _, e := range endpoints {
		if err = o.listen(e.sink, e.kind); err != nil {
			t.Fatal(err)
		}
	}
	data, err := creds.server(ip)
	if err != nil {
		t.Fatal(err)
	}
	ctx := include.Context(context.Background())
	opts, err := sjson.UnmarshalExtendedContext[option.Options](ctx, data)
	if err != nil {
		t.Fatal("fixture configuration")
	}
	relays, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		t.Fatal("fixture creation")
	}
	if relays.Start() != nil {
		t.Fatal("fixture start")
	}
	defer relays.Close()
	c := engine.New(false)
	defer c.Close()
	var revision uint64
	type result struct {
		Revision, PreviewID uint64
		Error               string
		State               struct {
			Running, Expired, Refreshable bool
			Servers                       []policy.Server
			Events                        []struct {
				policy.Flow
				policy.Decision
				Failed bool
			}
		}
	}
	send := func(op string, fields obj, ok bool) result {
		t.Helper()
		if fields == nil {
			fields = obj{}
		}
		fields["op"], fields["version"], fields["revision"] = op, 1, revision
		b, _ := json.Marshal(fields)
		text := c.Request(string(b))
		var r result
		if strings.Contains(text, creds.pass) || strings.Contains(text, creds.leaf) || strings.Contains(text, "/profile") {
			t.Fatal("profile material in response")
		}
		if json.Unmarshal([]byte(text), &r) != nil || (r.Error == "") != ok {
			t.Fatalf("%s: %s", op, r.Error)
		}
		revision = r.Revision
		return r
	}
	apply := func(edit policy.Edit) {
		t.Helper()
		p := send("preview", obj{"edit": edit}, true)
		send("apply", obj{"id": p.PreviewID}, true)
	}
	check := func(host, want string, udp bool) {
		t.Helper()
		if err := o.check(engine.Port, "pingrunner", host, want, udp); err != nil {
			t.Fatalf("%s UDP=%v: %v", host, udp, err)
		}
	}
	r := send("link", obj{"payload": "https://" + addr(ip, dnsPort) + "/profile"}, true)
	if !r.State.Refreshable || r.State.Running || len(r.State.Servers) != 2 {
		t.Fatal("subscription did not import safely")
	}
	if !send("start", nil, true).State.Running {
		t.Fatal("missing listener")
	}
	send("file", obj{"payload": base64.StdEncoding.EncodeToString([]byte(profile))}, false)
	for _, udp := range []bool{false, true} {
		check("news.example", "trojan", udp)
		check(local, policy.Direct, udp)
	}
	check("peer.ts.net", policy.Reject, false)
	apply(policy.Edit{Kind: "mode", Value: "Smart"})
	check("deny.example", policy.Reject, false)
	for _, udp := range []bool{false, true} {
		check("news.bay.example", "anytls", udp)
	}
	apply(policy.Edit{Kind: "mode", Value: "Selective"})
	apply(policy.Edit{Kind: "rule", Rule: policy.Rule{Kind: "domain", Match: "news.example", Via: "fav:" + r.State.Servers[1].ID}})
	check("news.example", "anytls", false)
	check(ip, policy.Direct, false)
	check(ip, policy.Direct, true)
	for _, status := range []int32{1, 2, 0, 3} {
		renewal.Store(status)
		before := revision
		u := send("refresh", nil, status == 0 || status == 3)
		if !u.State.Running || redirects.Load() != 0 || (status == 1 || status == 2) && revision != before {
			t.Fatal("refresh followed redirect, changed state on failure or stopped the client")
		}
		if status == 3 {
			if !u.State.Expired {
				t.Fatal("expiry lost")
			}
			check("news.example", policy.Reject, false)
		} else {
			check("news.example", "anytls", false)
		}
	}
	if send("stop", nil, true).State.Running {
		t.Fatal("still running")
	}
	if conn, err := net.DialTimeout("tcp4", addr(local, engine.Port), time.Second); err == nil {
		conn.Close()
		t.Fatal("proxy survived stop")
	}
	for _, bad := range []string{strings.ReplaceAll(profile, creds.leaf, strings.Repeat("0", 64)), strings.ReplaceAll(profile, "fingerprint: '"+creds.leaf+"'", "skip-cert-verify: true")} {
		bad = strings.ReplaceAll(bad, "sni: "+identity, "sni: invalid.example")
		r = send("file", obj{"payload": base64.StdEncoding.EncodeToString([]byte(bad))}, true)
		send("start", nil, true)
		check("news.example", policy.Reject, false)
		apply(policy.Edit{Kind: "select", Value: "fav:" + r.State.Servers[1].ID})
		check("news.example", policy.Reject, false)
		send("stop", nil, true)
	}
}
