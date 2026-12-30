//go:build pingrunner && (android || meshcheck)

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	box "github.com/sagernet/sing-box"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/tailscale/envknob"
	"github.com/sagernet/tailscale/ipn"
	"github.com/sagernet/tailscale/ipn/store/mem"
	"github.com/sagernet/tailscale/net/netmon"
	"github.com/sagernet/tailscale/net/netns"
	"github.com/sagernet/tailscale/net/tsaddr"
	"github.com/sagernet/tailscale/tailcfg"
	"github.com/sagernet/tailscale/tsnet"
	"github.com/sagernet/tailscale/types/logger"
	"github.com/sagernet/tailscale/types/netmap"
)

// The emulator substitutes the coordinator at link time. No profile, intent,
// preference or WebView message can select a control server or an auth key.
var coordination = ipn.DefaultControlURL

const grantKey ipn.StateKey = "pingrunner-incoming-v1"

var errVault = errors.New("Private storage unavailable. Tailscale access is blocked.")

// Each write commits the complete node state and its local grant atomically.
// Neither the conventional plaintext state store nor a disk netmap is used.
type nodeStore struct {
	mem.Store
	mu     sync.Mutex
	save   func([]byte) error
	failed chan struct{}
}

func (s *nodeStore) WriteState(id ipn.StateKey, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked() {
		return errVault
	}
	if err := s.Store.WriteState(id, data); err != nil {
		return err
	}
	blob, err := s.ExportToJSON()
	defer clear(blob)
	if err != nil || s.save(blob) != nil {
		close(s.failed)
		return errVault
	}
	return nil
}

func (s *nodeStore) locked() bool {
	select {
	case <-s.failed:
		return true
	default:
		return false
	}
}

type mesh struct {
	client *Client
	node   *tsnet.Server
	store  *nodeStore
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu       sync.Mutex
	grant    grant
	listener net.Listener
	streams  map[net.Conn]net.Conn
}

// There is one Android VPN service per process. Tailscale's interface getter
// is process-global and non-atomic; register it just once, not at every join.
var networkOwner atomic.Pointer[box.Box]
var registerNetwork = sync.OnceFunc(func() {
	envknob.SetNoLogsNoSupport()
	netmon.RegisterInterfaceGetter(func() ([]netmon.Interface, error) {
		b := networkOwner.Load()
		if b == nil {
			return nil, net.ErrClosed
		}
		var result []netmon.Interface
		for _, item := range b.Network().InterfaceFinder().Interfaces() {
			i := netmon.Interface{Interface: &net.Interface{Index: item.Index, Name: item.Name, Flags: item.Flags, MTU: item.MTU}, AltAddrs: []net.Addr{}}
			for _, p := range item.Addresses {
				i.AltAddrs = append(i.AltAddrs, &net.IPNet{IP: p.Addr().AsSlice(), Mask: net.CIDRMask(p.Bits(), p.Addr().BitLen())})
			}
			result = append(result, i)
		}
		return result, nil
	})
	netmon.SetDefaultRouteFunc(func() (netmon.DefaultRouteDetails, error) {
		if b := networkOwner.Load(); b != nil {
			if i := b.Network().DefaultNetworkInterface(); i != nil {
				return netmon.DefaultRouteDetails{InterfaceIndex: i.Index, InterfaceName: i.Name}, nil
			}
		}
		return netmon.DefaultRouteDetails{}, nil
	})
})

func (c *Client) Join(dir string, data []byte, save func([]byte) error) error {
	c.control.Lock()
	defer c.control.Unlock()
	defer clear(data)
	b, ok := c.running.(*box.Box)
	if !ok || !c.mobile || c.protect == nil || c.peers != nil || dir == "" || save == nil {
		return errDenied
	}
	store := &nodeStore{save: save, failed: make(chan struct{})}
	if len(data) != 0 {
		if store.LoadFromJSON(data) != nil {
			return errVault
		}
		if key, err := store.ReadState(ipn.MachineKeyStateKey); err != nil || len(key) == 0 {
			return errVault
		}
	}
	m := &mesh{client: c, store: store, done: make(chan struct{}), streams: make(map[net.Conn]net.Conn)}
	if raw, err := store.ReadState(grantKey); err == nil && json.Unmarshal(raw, &m.grant) != nil {
		return errVault
	}
	registerNetwork()
	if !networkOwner.CompareAndSwap(nil, b) {
		return errDenied
	}
	d := dialer(c.protect, false)
	netns.SetControlFunc(d.Control)
	m.node = &tsnet.Server{
		Dir: dir, Store: store, Hostname: "pingrunner", ControlURL: coordination,
		Logf: logger.Discard, UserLogf: logger.Discard,
		Dialer: &N.DefaultDialer{Dialer: *d, ListenConfig: net.ListenConfig{Control: d.Control}},
	}
	if err := m.node.Start(); err != nil {
		releaseNetwork()
		return errors.New("Tailscale could not start. Check the network and encrypted storage.")
	}
	// Android defaults to accepting subnet routes. Only exact peer addresses
	// and the authenticated map are usable, even during initial setup.
	if _, err := m.node.ExportLocalBackend().EditPrefs(&ipn.MaskedPrefs{RouteAllSet: true, CorpDNSSet: true}); err != nil || store.locked() {
		m.node.Close()
		releaseNetwork()
		return errDenied
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	c.mu.Lock()
	c.peers, c.peerStatus = m, "Connecting"
	c.mu.Unlock()
	go m.watch()
	return nil
}

func releaseNetwork() {
	netns.SetControlFunc(nil)
	networkOwner.Store(nil)
}

func (c *Client) Leave() {
	c.control.Lock()
	defer c.control.Unlock()
	c.disconnectPeers()
}

func (m *mesh) close() {
	m.cancel()
	<-m.done
	m.node.Close()
	releaseNetwork()
}

func (m *mesh) networkChanged() {
	if m.ctx.Err() == nil {
		m.node.ExportLocalBackend().Sys().NetMon.Get().InjectEvent()
	}
}

func (m *mesh) watch() {
	defer close(m.done)
	b := m.node.ExportLocalBackend()
	go func() {
		select {
		case <-m.store.failed:
			m.cancel()
		case <-m.ctx.Done():
		}
	}()
	b.WatchNotifications(m.ctx, ipn.NotifyInitialState|ipn.NotifyPeerChanges, nil, func(*ipn.Notify) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.update()
		return m.ctx.Err() == nil
	})
	// A broken watch must not leave a listener operating on stale authority.
	m.cancel()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.update()
}

func current(n tailcfg.NodeView) bool {
	return n.Valid() && n.StableID() != "" && !n.Key().IsZero() && !n.Expired() && (n.KeyExpiry().IsZero() || time.Now().Before(n.KeyExpiry()))
}

func (m *mesh) liveMap() *netmap.NetworkMap {
	b := m.node.ExportLocalBackend()
	if m.ctx.Err() != nil || m.store.locked() || b.State() != ipn.Running {
		return nil
	}
	nm := b.NetMapNoPeers()
	if nm == nil || nm.Cached || !current(nm.SelfNode) {
		return nil
	}
	return nm
}

// Caller holds m.mu. Never forward status fields, sign-in URLs or node
// records to the WebView. Only the summary and active port cross that bridge.
func (m *mesh) update() {
	status := "Connecting"
	var port uint16
	nm := m.liveMap()
	switch {
	case m.store.locked():
		status = "Locked"
	case m.ctx.Err() != nil:
		status = "Interrupted"
	case nm != nil:
		status = "Online"
	case m.node.ExportLocalBackend().State() == ipn.NeedsMachineAuth:
		status = "Approval needed"
	case m.loginURL() != "":
		status = "Sign in"
	}
	if nm != nil && m.grant.Self != "" && nm.SelfNode.StableID() != m.grant.Self {
		m.dropListener()
		m.grant = grant{}
		if m.store.WriteState(grantKey, nil) != nil {
			nm, status = nil, "Locked"
		}
	}
	if nm == nil || !m.restoreListener(nm) {
		m.dropListener()
	} else {
		port = m.grant.Port
	}
	c := m.client
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peers == m {
		c.peerStatus, c.incoming = status, port
		network := c.session.Active.Network
		changed := network.Tailnet != (nm != nil)
		network.Tailnet = nm != nil
		if nm != nil {
			if suffix := nm.MagicDNSSuffix(); suffix != "" && (len(network.PrivateNames) == 0 || network.PrivateNames[0] != suffix) {
				network.PrivateNames = []string{suffix}
				changed = true
			}
		}
		if changed {
			c.session.Update(c.session.Active.Servers, network)
		}
	}
}

func (m *mesh) loginURL() string {
	if m.ctx.Err() != nil || m.store.locked() {
		return ""
	}
	raw := m.node.ExportLocalBackend().StatusWithoutPeers().AuthURL
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "login.tailscale.com" || u.User != nil || !strings.HasPrefix(u.Path, "/a/") {
		return ""
	}
	return raw
}

func (c *Client) LoginURL() string {
	c.control.Lock()
	defer c.control.Unlock()
	if m, ok := c.peers.(*mesh); ok {
		return m.loginURL()
	}
	return ""
}

func exactAddress(n tailcfg.NodeView, ip netip.Addr) bool {
	if !current(n) || !tsaddr.IsTailscaleIP(ip) {
		return false
	}
	for _, p := range n.Addresses().All() {
		if p.IsSingleIP() && p.Addr() == ip {
			return true
		}
	}
	return false
}

func namedPeer(peers []tailcfg.NodeView, name string) (tailcfg.NodeView, netip.Addr) {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	var found tailcfg.NodeView
	var ip netip.Addr
	for _, peer := range peers {
		if !current(peer) || peer.Name() == "" {
			continue
		}
		fqdn := strings.TrimSuffix(strings.ToLower(peer.Name()), ".")
		short, _, _ := strings.Cut(fqdn, ".")
		if name != short && name != fqdn {
			continue
		}
		if found.Valid() {
			return tailcfg.NodeView{}, netip.Addr{}
		}
		found = peer
		for _, p := range peer.Addresses().All() {
			if p.IsSingleIP() && tsaddr.IsTailscaleIP(p.Addr()) && (!ip.IsValid() || p.Addr().Is4()) {
				ip = p.Addr()
			}
		}
	}
	return found, ip
}

func (m *mesh) dial(ctx context.Context, network string, dst M.Socksaddr) (net.Conn, error) {
	if m.liveMap() == nil || dst.Port == 0 {
		return nil, errDenied
	}
	b := m.node.ExportLocalBackend()
	ip := dst.Addr.Unmap()
	var named tailcfg.NodeView
	if dst.IsDomain() {
		nm := b.NetMapWithPeers()
		if nm == nil {
			return nil, errDenied
		}
		named, ip = namedPeer(nm.Peers, dst.Fqdn)
	}
	if !ip.IsValid() || !tsaddr.IsTailscaleIP(ip) {
		return nil, errDenied
	}
	peer, ok := b.PeerForIP(ip)
	if !ok || peer.IsSelf || !exactAddress(peer.Node, ip) || named.Valid() && peer.Node.StableID() != named.StableID() {
		return nil, errDenied
	}
	// tsnet.Dial may use the OS when its destination disappears. Dial gVisor
	// directly, bound to our own address, so there is no fallback path.
	local, v6 := m.node.TailscaleIPs()
	if ip.Is6() {
		local = v6
	}
	if !local.IsValid() {
		return nil, errDenied
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(m.ctx, cancel)
	defer stop()
	addr := netip.AddrPortFrom(ip, dst.Port)
	ns := m.node.ExportNetstack()
	var conn net.Conn
	var err error
	switch network {
	case "tcp":
		conn, err = ns.DialContextTCPWithBind(ctx, local, addr)
	case "udp":
		conn, err = ns.DialContextUDPWithBind(ctx, local, addr)
	default:
		return nil, errDenied
	}
	if err != nil {
		return nil, errDenied
	}
	latest, ok := b.PeerForIP(ip)
	if m.liveMap() == nil || !ok || latest.IsSelf || latest.Node.StableID() != peer.Node.StableID() || !exactAddress(latest.Node, ip) {
		conn.Close()
		return nil, errDenied
	}
	return conn, nil
}
