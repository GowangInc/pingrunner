//go:build pingrunner

package engine

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/bufio"
	"github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/service"
	"go4.org/netipx"
	"pingrunner/policy"
)

// Downloaded and digest-checked in the isolated build directory, never
// refreshed by a profile or fetched at runtime.
//
//go:embed cn.list
var cnList string

var country = sync.OnceValue(func() *netipx.IPSet {
	var b netipx.IPSetBuilder
	for line := range strings.Lines(cnList) {
		b.AddPrefix(netip.MustParsePrefix(strings.TrimSpace(line)))
	}
	set, err := b.IPSet()
	if err != nil {
		panic("Invalid pinned country data")
	}
	return set
})

const desktopConfig = `{
 "log":{"disabled":true},
 "inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":%d}],
 "outbounds":[{"type":"pingrunner","tag":"policy"}],
 "route":{"find_process":true,"rules":[{"network":"udp","action":"route","outbound":"policy","udp_connect":true}],"final":"policy"}
}`

// Android DNS yields a local synthetic address. The original name survives
// until app attribution and policy selection. No fallback DNS server exists.
const mobileConfig = `{
 "log":{"disabled":true},
 "inbounds":[{"type":"tun","address":["172.30.255.1/30","fdfe:dcba:9876::1/126"],"mtu":1400,"stack":"gvisor","auto_route":true}],
 "outbounds":[{"type":"pingrunner","tag":"policy"}],
 "dns":{"servers":[{"type":"hosts","tag":"empty"},{"type":"fakeip","tag":"mapped","inet4_range":"198.18.0.0/15","inet6_range":"2001:2::/48"}],
  "rules":[{"query_type":["A","AAAA"],"action":"route","server":"mapped"}],"final":"empty"},
 "route":{"auto_detect_interface":true,"find_process":true,"rules":[
  {"port":53,"action":"hijack-dns"},
  {"network":"udp","action":"route","outbound":"policy","udp_connect":true}],"final":"policy"}
}`

type traffic struct {
	down, up atomic.Int64
}

type router struct {
	outbound.Adapter
	client *Client
	totals *traffic
}

// Only the native Android service can attach a peer transport. It never
// receives a public dialer, a subscription, or a fallback destination.
type peerLink interface {
	dial(context.Context, string, M.Socksaddr) (net.Conn, error)
	networkChanged()
	close()
}

func (r *router) InterfaceUpdated(context.Context) {
	c := r.client
	c.mu.Lock()
	link := c.peers
	c.mu.Unlock()
	if link != nil {
		link.networkChanged()
	}
}

func (c *Client) openEngine(ctx context.Context, port int) (io.Closer, error) {
	if !c.mobile {
		ctx = include.Context(ctx)
	}
	registry := service.FromContext[adapter.OutboundRegistry](ctx).(*outbound.Registry)
	outbound.Register[struct{}](registry, "pingrunner", func(_ context.Context, _ adapter.Router, _ log.ContextLogger, tag string, _ struct{}) (adapter.Outbound, error) {
		return &router{outbound.NewAdapter("pingrunner", tag, []string{"tcp", "udp"}, nil), c, c.totals}, nil
	})
	config := mobileConfig
	if !c.mobile {
		config = fmt.Sprintf(desktopConfig, port)
	}
	opts, err := json.UnmarshalExtendedContext[option.Options](ctx, []byte(config))
	if err != nil {
		return nil, err
	}
	instance, err := box.New(box.Options{Options: opts, Context: ctx})
	if err != nil {
		return nil, err
	}
	if err = instance.Start(); err != nil {
		return nil, err
	}
	return instance, nil
}

type event struct {
	policy.Flow
	policy.Decision
	Network string `json:"network"`
	Failed  bool   `json:"failed"`
	Time    int64  `json:"time"`
}

func (c *Client) observe(e event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.events) == 32 {
		c.events = c.events[:31]
	}
	c.events = append(c.events, event{})
	copy(c.events[1:], c.events)
	c.events[0] = e
	c.sequence++
}

func owner(ctx context.Context, mobile bool) string {
	m := adapter.ContextFrom(ctx)
	if m == nil || m.ProcessInfo == nil {
		return ""
	}
	if mobile {
		if len(m.ProcessInfo.AndroidPackageNames) == 1 {
			return m.ProcessInfo.AndroidPackageNames[0]
		}
		return ""
	}
	if m.ProcessInfo.ProcessPath != "" {
		return filepath.Base(m.ProcessInfo.ProcessPath)
	}
	return ""
}

func (r *router) DialContext(ctx context.Context, network string, dst M.Socksaddr) (conn net.Conn, err error) {
	c := r.client
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	f := policy.Flow{Host: dst.AddrString(), App: owner(ctx, c.mobile)}
	c.mu.Lock()
	p, nodes, protect, revision := c.session.Active, c.pool, c.protect, c.session.Generation
	link := c.peers
	if c.expired() {
		p.Enabled = false
	}
	c.mu.Unlock()
	var resolved netip.Addr
	d := p.Decide(f, func(host string) netip.Addr {
		addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err == nil && len(addrs) > 0 {
			resolved = addrs[0].Unmap()
		}
		return resolved
	}, func(addr netip.Addr) bool { return country().Contains(addr) })
	defer func() {
		c.observe(event{f, d, network, err != nil, time.Now().Unix()})
		// Count app payload once, outside relay framing and internal probes.
		if err == nil && r.totals != nil {
			conn = bufio.NewInt64CounterConn(conn, []*atomic.Int64{&r.totals.down}, []*atomic.Int64{&r.totals.up})
		}
	}()
	if d.Blocked {
		return nil, errDenied
	}
	if d.Via == policy.Private {
		if link == nil {
			return nil, errDenied
		}
		return link.dial(ctx, network, dst)
	}
	// A rule edit or inventory change during lookup must not dispatch an
	// obsolete Favorites decision. Sockets already open continue unaffected.
	c.mu.Lock()
	stale := revision != c.session.Generation || c.pool != nodes || c.expired() && d.Server != ""
	c.mu.Unlock()
	if stale {
		return nil, policy.ErrStale
	}
	// The resolved address exists only to match provider CIDR and country
	// rules. Keep the hostname for dialing: local resolvers on this network
	// can return poisoned addresses, while the node resolves the name itself.
	if d.Via == policy.Direct {
		// Never forward an internal name to an upstream resolver.
		if dst.IsDomain() && !policy.PublicHost(dst.Fqdn) {
			return nil, errDenied
		}
		if !c.mobile && dst.Addr.IsLoopback() && dst.Port == Port {
			return nil, errDenied
		}
		return dialer(protect, dst.IsDomain()).DialContext(ctx, network, dst.String())
	}
	if d.Server == "" || nodes == nil {
		return nil, errDenied
	}
	return nodes.dial(ctx, d.Server, network, dst)
}

// Only connected, destination-bound UDP is permitted. No packet can reuse
// an association to send to an address that policy has not examined.
func (*router) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, errDenied
}
