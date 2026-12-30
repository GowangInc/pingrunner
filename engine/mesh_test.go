//go:build pingrunner && meshcheck

package engine

import (
	"bytes"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/sagernet/tailscale/ipn"
	"github.com/sagernet/tailscale/tailcfg"
	"github.com/sagernet/tailscale/types/key"
)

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
