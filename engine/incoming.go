//go:build pingrunner && (android || meshcheck)

package engine

import (
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/sagernet/tailscale/tailcfg"
	"github.com/sagernet/tailscale/types/netmap"
	"github.com/sagernet/tailscale/wgengine/filter"
)

type grant struct {
	Self, Peer tailcfg.StableNodeID
	Port       uint16
}

type device struct {
	ID   tailcfg.StableNodeID
	Name string
	IPs  []string
}

func describe(n tailcfg.NodeView) device {
	d := device{ID: n.StableID(), Name: strings.TrimSuffix(n.Name(), ".")}
	for _, p := range n.Addresses().All() {
		if exactAddress(n, p.Addr()) {
			d.IPs = append(d.IPs, p.Addr().String())
		}
	}
	return d
}

// This list goes only to Android's native confirmation, never the WebView.
func (c *Client) Devices() (string, error) {
	c.control.Lock()
	defer c.control.Unlock()
	m, ok := c.peers.(*mesh)
	if !ok {
		return "", errDenied
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var result struct {
		Local   device
		Peers   []device
		Grant   grant
		Sharing bool
	}
	result.Grant, result.Sharing = m.grant, m.listener != nil
	if m.liveMap() != nil {
		nm := m.node.ExportLocalBackend().NetMapWithPeers()
		if nm == nil || !current(nm.SelfNode) {
			return "", errDenied
		}
		result.Local = describe(nm.SelfNode)
		for _, n := range nm.Peers {
			if current(n) && !n.IsJailed() && n.StableID() != result.Local.ID {
				if d := describe(n); len(d.IPs) != 0 {
					result.Peers = append(result.Peers, d)
				}
			}
		}
	}
	data, err := json.Marshal(result)
	return string(data), err
}

// An empty triple revokes even if the coordinator is down. Replacement
// requires an explicit revoke, so a stale picker cannot change an active grant.
func (c *Client) Share(self, peer string, port int) error {
	c.control.Lock()
	defer c.control.Unlock()
	m, ok := c.peers.(*mesh)
	if !ok {
		return errDenied
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var next grant
	var data []byte
	if self != "" || peer != "" || port != 0 {
		nm := m.liveMap()
		if nm == nil || m.grant.Port != 0 || self != string(nm.SelfNode.StableID()) || self == peer || peer == "" || port < 1 || port > 65535 {
			return errDenied
		}
		next = grant{nm.SelfNode.StableID(), tailcfg.StableNodeID(peer), uint16(port)}
		if !m.permitted(nm, next) {
			return errDenied
		}
		data, _ = json.Marshal(next)
	}
	m.dropListener()
	m.grant = grant{}
	if err := m.store.WriteState(grantKey, data); err != nil {
		m.update()
		return errVault
	}
	m.grant = next
	m.update()
	return nil
}

func (m *mesh) authorized(g grant, src, dst netip.Addr) bool {
	nm := m.liveMap()
	if nm == nil || g.Port == 0 || g.Self != nm.SelfNode.StableID() || g.Self == g.Peer || !exactAddress(nm.SelfNode, dst) {
		return false
	}
	b := m.node.ExportLocalBackend()
	peer, ok := b.PeerForIP(src)
	if !ok || peer.IsSelf || !exactAddress(peer.Node, src) || peer.Node.StableID() != g.Peer || peer.Node.IsJailed() {
		return false
	}
	// The node filters the SYN as well. Recheck the live filter to withdraw
	// existing streams if the administrator changes policy after acceptance.
	f := b.Sys().Engine.Get().GetFilter()
	return f != nil && f.CheckTCP(src, dst, g.Port) == filter.Accept
}

func (m *mesh) permitted(nm *netmap.NetworkMap, g grant) bool {
	if g.Port == 0 || g.Self != nm.SelfNode.StableID() {
		return false
	}
	full := m.node.ExportLocalBackend().NetMapWithPeers()
	if full == nil {
		return false
	}
	for _, peer := range full.Peers {
		if peer.StableID() != g.Peer {
			continue
		}
		for _, src := range peer.Addresses().All() {
			for _, dst := range nm.SelfNode.Addresses().All() {
				if src.Addr().Is4() == dst.Addr().Is4() && m.authorized(g, src.Addr(), dst.Addr()) {
					return true
				}
			}
		}
	}
	return false
}

func (m *mesh) accepts(conn net.Conn) bool {
	src, e1 := netip.ParseAddrPort(conn.RemoteAddr().String())
	dst, e2 := netip.ParseAddrPort(conn.LocalAddr().String())
	return e1 == nil && e2 == nil && dst.Port() == m.grant.Port && m.authorized(m.grant, src.Addr(), dst.Addr())
}

// m.mu protects the listener generation, the grant and both ends of a stream.
func (m *mesh) restoreListener(nm *netmap.NetworkMap) bool {
	if !m.permitted(nm, m.grant) {
		return false
	}
	if m.listener == nil {
		// tsnet's wildcard matches only the node's own two tailnet addresses.
		ln, err := m.node.Listen("tcp", ":"+strconv.Itoa(int(m.grant.Port)))
		if err != nil {
			return false
		}
		m.listener = ln
		go m.accept(ln)
	}
	for remote, local := range m.streams {
		if !m.accepts(remote) {
			remote.Close()
			local.Close()
			delete(m.streams, remote)
		}
	}
	return true
}

func (m *mesh) dropListener() {
	if m.listener != nil {
		m.listener.Close()
		m.listener = nil
	}
	for remote, local := range m.streams {
		remote.Close()
		local.Close()
		delete(m.streams, remote)
	}
}

func (m *mesh) accept(ln net.Listener) {
	for {
		remote, err := ln.Accept()
		if err != nil {
			return
		}
		m.mu.Lock()
		if m.listener != ln || !m.accepts(remote) {
			m.mu.Unlock()
			remote.Close()
			continue
		}
		// No target host, address or second port is ever supplied by the peer.
		d := net.Dialer{Timeout: time.Second}
		local, err := d.DialContext(m.ctx, "tcp4", "127.0.0.1:"+strconv.Itoa(int(m.grant.Port)))
		if err != nil {
			m.mu.Unlock()
			remote.Close()
			continue
		}
		m.streams[remote] = local
		m.mu.Unlock()
		go m.forward(remote, local)
	}
}

func (m *mesh) forward(remote, local net.Conn) {
	copySide := func(dst, src net.Conn) {
		_, err := io.Copy(dst, src)
		if w, ok := dst.(interface{ CloseWrite() error }); ok && err == nil {
			w.CloseWrite()
		} else {
			dst.Close()
		}
	}
	done := make(chan struct{})
	go func() { copySide(local, remote); close(done) }()
	copySide(remote, local)
	<-done
	local.Close()
	remote.Close()
	m.mu.Lock()
	delete(m.streams, remote)
	m.mu.Unlock()
}
