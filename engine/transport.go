//go:build pingrunner

// Package engine is the native data plane. Only its display model goes to WebKit.
package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/anytls/sing-anytls"
	btls "github.com/sagernet/sing-box/common/tls"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/transport/trojan"
	"github.com/sagernet/sing/common/bufio"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"
	"pingrunner/policy"
)

var errDenied = errors.New("Route refused.")

type protectFunc func(int) error

// Control is called with the actual numeric destination after DNS, including
// every Happy Eyeballs attempt. A second lookup cannot redirect us to a peer.
func dialer(protect protectFunc, public bool) *net.Dialer {
	return &net.Dialer{Timeout: 12 * time.Second, Control: func(_, address string, raw syscall.RawConn) error {
		if public {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !policy.PublicHost(ap.Addr().String()) {
				return errDenied
			}
		}
		if protect == nil {
			return nil
		}
		var result error
		if err := raw.Control(func(fd uintptr) { result = protect(int(fd)) }); err != nil {
			return err
		}
		return result
	}}
}

// Installed only in builds with Android shade support.
var tcpPing func(*net.TCPConn) int64

type relaySample struct {
	socket *net.TCPConn
	ping   int64
}

type uplink struct {
	address string
	config  btls.Config
	pin     []byte
	udp     bool
	key     [56]byte
	any     *anytls.Client
	protect protectFunc
	last    atomic.Pointer[relaySample]
}

func newUplink(t policy.Transport, protect protectFunc) (*uplink, error) {
	pin, err := hex.DecodeString(t.Fingerprint)
	if err != nil || len(pin) != 0 && len(pin) != sha256.Size {
		return nil, policy.ErrProfile
	}
	// A Clash fingerprint covers the DER leaf, not its public key. Only
	// that explicit trust anchor replaces PKI; never honor a bare skip flag.
	options := option.OutboundTLSOptions{Enabled: true, ServerName: t.SNI, ALPN: t.ALPN, Insecure: len(pin) > 0, MinVersion: "1.2"}
	if t.Client != "" {
		options.UTLS = &option.OutboundUTLSOptions{Enabled: true, Fingerprint: t.Client}
	}
	config, err := btls.NewClient(context.Background(), logger.NOP(), t.Endpoint, options)
	if err != nil {
		return nil, policy.ErrProfile
	}
	u := &uplink{address: net.JoinHostPort(t.Endpoint, strconv.Itoa(int(t.Port))), config: config, pin: pin, udp: t.UDP, protect: protect}
	if t.Protocol == "trojan" {
		u.key = trojan.Key(t.Credential)
	} else {
		settings := anytls.ClientConfig{DialOut: u.open, MinIdleSession: t.MinIdle, Logger: logger.NOP()}
		settings.Password = t.Credential
		u.any, err = anytls.NewClient(context.Background(), settings)
		if err != nil {
			return nil, policy.ErrProfile
		}
	}
	return u, nil
}

func (u *uplink) open(ctx context.Context) (net.Conn, error) {
	raw, err := dialer(u.protect, true).DialContext(ctx, "tcp", u.address)
	if err != nil {
		return nil, err
	}
	conn, err := btls.ClientHandshake(ctx, raw, u.config)
	if err != nil {
		raw.Close()
		return nil, err
	}
	if len(u.pin) != 0 {
		chain := conn.ConnectionState().PeerCertificates
		if len(chain) == 0 || sha256.Sum256(chain[0].Raw) != [32]byte(u.pin) {
			conn.Close()
			return nil, errDenied
		}
	}
	if u.protect != nil && tcpPing != nil {
		tcp := raw.(*net.TCPConn)
		u.last.Store(&relaySample{tcp, tcpPing(tcp)})
	}
	return conn, nil
}

func (u *uplink) dial(ctx context.Context, network string, dst M.Socksaddr) (net.Conn, error) {
	if network != "tcp" && (network != "udp" || !u.udp) {
		return nil, errDenied
	}
	if u.any != nil {
		if network == "tcp" {
			return u.any.CreateProxy(ctx, dst)
		}
		c, err := u.any.CreateProxy(ctx, uot.RequestDestination(uot.Version))
		if err != nil {
			return nil, err
		}
		return uot.NewLazyConn(c, uot.Request{IsConnect: true, Destination: dst}), nil
	}
	c, err := u.open(ctx)
	if err != nil {
		return nil, err
	}
	if network == "udp" {
		return bufio.NewBindPacketConn(trojan.NewClientPacketConn(c, u.key), dst), nil
	}
	return trojan.NewClientConn(c, u.key, dst), nil
}

// An inventory replacement withdraws new access immediately. AnyTLS sessions
// already in use drain before the retired pool closes its idle connections.
type pool struct {
	nodes   map[string]*uplink
	mu      sync.Mutex
	users   int
	retired bool
}

func makePool(nodes map[string]policy.Transport, protect protectFunc) (*pool, error) {
	p := &pool{nodes: make(map[string]*uplink, len(nodes))}
	for id, t := range nodes {
		u, err := newUplink(t, protect)
		if err != nil {
			p.release(true)
			return nil, err
		}
		p.nodes[id] = u
	}
	if len(p.nodes) == 0 {
		return nil, policy.ErrProfile
	}
	return p, nil
}

func (p *pool) release(retire bool) {
	p.mu.Lock()
	if retire {
		p.retired = true
	} else {
		p.users--
	}
	closeNow := p.retired && p.users == 0
	p.mu.Unlock()
	if closeNow {
		for _, u := range p.nodes {
			if u.any != nil {
				u.any.Close()
			}
		}
	}
}

type leased struct {
	net.Conn
	pool *pool
	once sync.Once
}

func (l *leased) Close() error {
	err := l.Conn.Close()
	l.once.Do(func() { l.pool.release(false) })
	return err
}

func (p *pool) dial(ctx context.Context, id, network string, dst M.Socksaddr) (net.Conn, error) {
	p.mu.Lock()
	u := p.nodes[id]
	if p.retired || u == nil {
		p.mu.Unlock()
		return nil, errDenied
	}
	p.users++
	p.mu.Unlock()
	conn, err := u.dial(ctx, network, dst)
	if err != nil {
		p.release(false)
		return nil, err
	}
	return &leased{Conn: conn, pool: p}, nil
}
