//go:build pingrunner && (android || meshcheck)

package engine

import (
	"encoding/json"
	"fmt"
	"net"

	"github.com/sagernet/sing/common/control"
	"golang.org/x/sys/unix"
	"pingrunner/policy"
)

func init() {
	tcpPing = func(conn *net.TCPConn) (ms int64) {
		control.Conn(conn, func(fd uintptr) error {
			info, err := unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO)
			if err == nil && info.Rtt != 0 {
				ms = max(1, (int64(info.Rtt)+500)/1000)
			}
			return err
		})
		return ms
	}
}

type shadeSample struct {
	Name    string      `json:"name"`
	Mode    policy.Mode `json:"mode"`
	Started int64       `json:"started"`
	Down    int64       `json:"down"`
	Up      int64       `json:"up"`
	Ping    int64       `json:"ping"`
	Testing string      `json:"testing,omitempty"`
}

// Shade reads only the active VPN, without polling the full UI or starting a test.
func (c *Client) Shade() string {
	c.mu.Lock()
	if c.running == nil || c.totals == nil {
		c.mu.Unlock()
		return ""
	}
	p := c.session.Active
	s := shadeSample{Mode: p.Mode, Started: c.started, Down: c.totals.down.Load(), Up: c.totals.up.Load()}
	var last *relaySample
	if c.expired() {
		s.Name = "Subscription expired · renew in Pingrunner"
	} else if d := p.Resolve(policy.Default, "Default server"); d.Blocked {
		s.Name = "Blocked · " + d.Reason
	} else if server, ok := p.Server(d.Server); ok {
		s.Name = server.Name
		last = c.pool.nodes[d.Server].last.Load()
	} else {
		s.Name = d.Via
	}
	if c.testCancel != nil {
		s.Testing = fmt.Sprintf("Testing %d/%d", c.finished, c.total)
	}
	c.mu.Unlock()
	if last != nil {
		s.Ping = tcpPing(last.socket)
		if s.Ping == 0 {
			// The connection may have closed between notification ticks.
			s.Ping = last.ping
		}
	}
	b, _ := json.Marshal(s)
	return string(b)
}
