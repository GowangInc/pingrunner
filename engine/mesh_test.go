//go:build pingrunner && meshcheck

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/tailscale/ipn"
	"github.com/sagernet/tailscale/tailcfg"
	"github.com/sagernet/tailscale/types/key"
)

func TestShade(t *testing.T) {
	c := New(true)
	defer c.Close()
	text, _ := fixture()
	if err := c.install(snapshot{Profile: []byte(text)}, "file"); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:9366")
	if err != nil {
		t.Fatal(err)
	}
	c.running, c.totals = ln, new(traffic)
	r := router{client: c, totals: c.totals}
	conn, err := r.DialContext(context.Background(), "tcp", M.ParseSocksaddr(ln.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	peer, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if _, err = conn.Write([]byte("up")); err != nil {
		t.Fatal(err)
	}
	if _, err = peer.Write([]byte("down")); err != nil {
		t.Fatal(err)
	}
	if _, err = io.ReadFull(conn, make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	sample := func() shadeSample {
		t.Helper()
		var s shadeSample
		if err := json.Unmarshal([]byte(c.Shade()), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := sample(); s.Up != 2 || s.Down != 4 || s.Ping != 0 || s.Name != "US East" {
		t.Fatalf("unexpected transfer: %+v", s)
	}
	tcp := peer.(*net.TCPConn)
	p := &c.session.Active
	c.pool.nodes[p.Servers[0].ID].last.Store(&relaySample{tcp, tcpPing(tcp)})
	peer.Close()
	if sample().Ping <= 0 {
		t.Fatal("lost the sample for a short-lived connection")
	}
	p.Selection = "region:HK"
	if s := sample(); s.Ping != 0 || s.Name != "HK Bay" {
		t.Fatal("previous server's ping followed a region change")
	}
}

func TestPeerSelection(t *testing.T) {
	ip := netip.AddrFrom4([4]byte{100, 64, 1, 2})
	v6 := netip.MustParsePrefix("fd7a:115c:a1e0::/48").Addr().Next()
	peer := tailcfg.Node{StableID: "node-one", Key: key.NewNode().Public(), Name: "files.group.example.",
		Addresses: []netip.Prefix{netip.PrefixFrom(v6, 128), netip.PrefixFrom(ip, 32)}}
	other := tailcfg.Node{StableID: "node-two", Key: key.NewNode().Public(), Name: "files.second.example.",
		Addresses: []netip.Prefix{netip.PrefixFrom(ip.Next(), 32)}}
	peers := []tailcfg.NodeView{peer.View(), other.View()}
	for _, name := range []string{"files", "missing", "files.other.example"} {
		if _, addr := namedPeer(peers, name); addr.IsValid() {
			t.Fatal("ambiguous or unknown peer resolved")
		}
	}
	if n, addr := namedPeer(peers, "FILES.group.EXAMPLE."); addr != ip || n.StableID() != peer.StableID {
		t.Fatal("qualified peer did not resolve uniquely")
	}
	if !exactAddress(peer.View(), v6) || exactAddress(peer.View(), ip.Next()) {
		t.Fatal("peer address was not an exact match")
	}
	peer.Addresses = []netip.Prefix{netip.PrefixFrom(ip, 24)}
	if exactAddress(peer.View(), ip) {
		t.Fatal("subnet route treated as peer address")
	}
	peer.Addresses = []netip.Prefix{netip.PrefixFrom(v6, 128)}
	if _, addr := namedPeer(peers[:1], "files"); addr != v6 {
		t.Fatal("IPv6-only peer did not resolve")
	}
	peer.KeyExpiry = time.Unix(1, 0)
	if _, addr := namedPeer(peers[:1], "files"); addr.IsValid() || exactAddress(peer.View(), v6) {
		t.Fatal("expired peer still reachable")
	}
}

func TestGrantStorageFailure(t *testing.T) {
	var sealedInput []byte
	store := &nodeStore{failed: make(chan struct{}), save: func(data []byte) error {
		sealedInput = bytes.Clone(data)
		return nil
	}}
	if err := store.WriteState(grantKey, []byte("choice")); err != nil {
		t.Fatal(err)
	}
	restored := new(nodeStore)
	if restored.LoadFromJSON(sealedInput) != nil {
		t.Fatal("invalid snapshot")
	}
	if v, err := restored.ReadState(grantKey); err != nil || string(v) != "choice" {
		t.Fatal("saved grant was lost")
	}
	if err := store.WriteState(grantKey, nil); err != nil || restored.LoadFromJSON(sealedInput) != nil {
		t.Fatal("could not persist revocation")
	}
	var fresh nodeStore
	if fresh.LoadFromJSON(sealedInput) != nil {
		t.Fatal("invalid revocation snapshot")
	}
	if _, err := fresh.ReadState(grantKey); !errors.Is(err, ipn.ErrStateNotExist) {
		t.Fatal("revoked grant present after restart")
	}
	store.save = func([]byte) error { return errors.New("unavailable") }
	if store.WriteState(grantKey, []byte("grant")) != errVault || !store.locked() {
		t.Fatal("failed write left private access enabled")
	}
	store.save = func([]byte) error { t.Fatal("locked store used again"); return nil }
	if store.WriteState(grantKey, nil) != errVault {
		t.Fatal("failed vault reopened silently")
	}
}
