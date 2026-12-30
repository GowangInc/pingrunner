package checks

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"pingrunner/policy"
)

//go:embed routes.json
var cases []byte

type routeCase struct {
	Host, Selective, Smart, Global string
	UDP                            bool
}

// Start must consume the supplied bytes without passing them through disk, logs
// or process arguments, and return only after the local listener has opened.
type Start func(engine string, config []byte, port int) (io.Closer, error)

type observer struct {
	closers []io.Closer
	workers sync.WaitGroup
	mu      sync.Mutex
	dns     []string
	hits    int
}

func (o *observer) close() {
	for _, c := range o.closers {
		c.Close()
	}
	o.workers.Wait()
}

func addr(ip string, port int) string { return net.JoinHostPort(ip, fmt.Sprint(port)) }

func (o *observer) listen(ip, via string) error {
	tcp, err := net.Listen("tcp4", addr(ip, observerPort))
	if err != nil {
		return err
	}
	o.closers = append(o.closers, tcp)
	udp, err := net.ListenPacket("udp4", addr(ip, observerPort))
	if err != nil {
		return err
	}
	o.closers = append(o.closers, udp)
	reply := func(buf []byte) []byte {
		o.mu.Lock()
		o.hits++
		o.mu.Unlock()
		return append(buf, via...)
	}
	o.workers.Add(2)
	go func() {
		defer o.workers.Done()
		for {
			c, err := tcp.Accept()
			if err != nil {
				return
			}
			c.SetDeadline(time.Now().Add(2 * time.Second))
			var buf [32]byte
			if _, err := io.ReadFull(c, buf[:16]); err == nil {
				c.Write(reply(buf[:16]))
			}
			c.Close()
		}
	}()
	go func() {
		defer o.workers.Done()
		var buf [64]byte
		for {
			n, remote, err := udp.ReadFrom(buf[:])
			if err != nil {
				return
			}
			if n == 16 {
				udp.WriteTo(reply(buf[:n]), remote)
			}
		}
	}()
	return nil
}

// Public fixture names only ever resolve to the loopback observer.
// Record even denied questions so a private DNS attempt fails the run.
func (o *observer) names() error {
	conn, err := net.ListenPacket("udp4", addr(local, dnsPort))
	if err != nil {
		return err
	}
	o.closers = append(o.closers, conn)
	o.workers.Add(1)
	go func() {
		defer o.workers.Done()
		var buf [1500]byte
		for {
			n, client, err := conn.ReadFrom(buf[:])
			if err != nil {
				return
			}
			if n < 17 || binary.BigEndian.Uint16(buf[4:]) != 1 {
				continue
			}
			i := 12
			var labels []string
			for i < n && buf[i] != 0 {
				length := int(buf[i])
				i++
				if length > 63 || i+length >= n {
					i = n
					break
				}
				labels = append(labels, string(buf[i:i+length]))
				i += length
			}
			if i+5 > n {
				continue
			}
			name := strings.ToLower(strings.Join(labels, "."))
			o.mu.Lock()
			o.dns = append(o.dns, name)
			o.mu.Unlock()
			answer := buf[:i+5]
			answer[2], answer[3] = 0x81, 0x80
			clear(answer[6:12])
			if strings.HasSuffix(name, ".example") && !strings.HasSuffix(name, ".team.example") {
				if binary.BigEndian.Uint16(buf[i+1:]) == 1 {
					answer[7] = 1
					answer = append(answer, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 1, 0, 4, 127, 0, 0, 1)
				}
			} else {
				answer[3] = 0x83
			}
			conn.WriteTo(answer, client)
		}
	}()
	return nil
}

func encodeTarget(host string, port int) []byte {
	var buf []byte
	if ip, err := netip.ParseAddr(host); err == nil {
		kind := byte(1)
		if ip.Is6() {
			kind = 4
		}
		buf = append([]byte{kind}, ip.AsSlice()...)
	} else {
		buf = append([]byte{3, byte(len(host))}, host...)
	}
	return binary.BigEndian.AppendUint16(buf, uint16(port))
}

func readAddr(r io.Reader) (string, error) {
	var b [258]byte
	if _, err := io.ReadFull(r, b[:1]); err != nil {
		return "", err
	}
	var n int
	kind := b[0]
	switch kind {
	case 1:
		n = 4
	case 4:
		n = 16
	case 3:
		if _, err := io.ReadFull(r, b[:1]); err != nil {
			return "", err
		}
		n = int(b[0])
	default:
		return "", errors.New("invalid SOCKS address")
	}
	if _, err := io.ReadFull(r, b[:n+2]); err != nil {
		return "", err
	}
	port := int(binary.BigEndian.Uint16(b[n:]))
	if kind == 3 {
		return addr(string(b[:n]), port), nil
	}
	return addr(net.IP(b[:n]).String(), port), nil
}

// A listener accepting CONNECT is not evidence: require the nonce back from
// the destination reached through the selected TLS transport.
func exchange(port int, host string, udp bool) (string, error) {
	conn, err := net.DialTimeout("tcp4", addr(local, port), time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	// Mihomo retries a failed TLS dial for up to five seconds. Wait for
	// its actual refusal; our own deadline must never count as a rejection.
	deadline := time.Now().Add(6 * time.Second)
	conn.SetDeadline(deadline)
	if _, err = conn.Write([]byte{5, 1, 0}); err != nil {
		return "", err
	}
	var header [3]byte
	if _, err = io.ReadFull(conn, header[:2]); err != nil || header[0] != 5 || header[1] != 0 {
		return "", errors.New("SOCKS greeting failed")
	}
	target := encodeTarget(host, observerPort)
	request := append([]byte{5, 1, 0}, target...)
	if udp {
		request = append([]byte{5, 3, 0}, encodeTarget("0.0.0.0", 0)...)
	}
	if _, err = conn.Write(request); err != nil {
		return "", err
	}
	if _, err = io.ReadFull(conn, header[:]); err != nil || header[1] != 0 {
		if !udp && !isTimeout(err) {
			return policy.Reject, nil
		}
		return "", errors.New("SOCKS request did not complete")
	}
	if header[0] != 5 || header[2] != 0 {
		return "", errors.New("invalid SOCKS reply")
	}
	relay, err := readAddr(conn)
	if err != nil {
		return "", err
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return "", err
	}
	var response []byte
	if udp {
		ip, _, err := net.SplitHostPort(relay)
		if err != nil || !net.ParseIP(ip).IsLoopback() {
			return "", errors.New("non-loopback UDP relay")
		}
		u, err := net.DialTimeout("udp", relay, time.Second)
		if err != nil {
			return "", err
		}
		defer u.Close()
		u.SetDeadline(deadline)
		packet := append([]byte{0, 0, 0}, target...)
		if _, err = u.Write(append(packet, nonce[:]...)); err != nil {
			return "", err
		}
		var buf [512]byte
		n, err := u.Read(buf[:])
		if err != nil {
			return "", err
		}
		if n < 4 || buf[0] != 0 || buf[1] != 0 || buf[2] != 0 {
			return "", errors.New("invalid UDP header")
		}
		r := bytes.NewReader(buf[3:n])
		source, err := readAddr(r)
		if err != nil {
			return "", err
		}
		if net.ParseIP(host) != nil && source != addr(host, observerPort) {
			return "", errors.New("unexpected UDP reply address")
		}
		response = buf[n-r.Len() : n]
	} else {
		if _, err = conn.Write(nonce[:]); err != nil {
			if isTimeout(err) {
				return "", err
			}
			return policy.Reject, nil
		}
		response, err = io.ReadAll(io.LimitReader(conn, 64))
		if len(response) == 0 && !isTimeout(err) {
			return policy.Reject, nil
		}
		if err != nil && len(response) == 0 {
			return "", err
		}
	}
	if !bytes.HasPrefix(response, nonce[:]) {
		return "", errors.New("destination nonce mismatch")
	}
	return string(response[len(nonce):]), nil
}

func isTimeout(err error) bool { var ne net.Error; return errors.As(err, &ne) && ne.Timeout() }

func (o *observer) check(port int, engine, host, want string, udp bool) error {
	o.mu.Lock()
	before, queries := o.hits, len(o.dns)
	o.mu.Unlock()
	got, err := exchange(port, host, udp)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("expected %s; observed %s", want, got)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if (want == policy.Reject && o.hits != before) || (want != policy.Reject && o.hits != before+1) {
		return errors.New("unexpected destination traffic")
	}
	// Mihomo resolves a SOCKS UDP hostname locally before opening the
	// transport; sing-box can send the name. Neither may look up a denial.
	resolveUDP := udp && engine == "mihomo" && want != policy.Reject && net.ParseIP(host) == nil
	if resolveUDP && len(o.dns) == queries {
		return errors.New("missing UDP resolver observation")
	}
	for _, q := range o.dns[queries:] {
		if q != host || (want != policy.Direct && !resolveUDP) {
			return errors.New("unexpected DNS lookup")
		}
	}
	return nil
}

func Run(engine string, start Start) (string, error) {
	if engine != "mihomo" && engine != "sing-box" {
		return "", errors.New("unknown test engine")
	}
	var inputs []routeCase
	if json.Unmarshal(cases, &inputs) != nil || len(inputs) == 0 {
		return "", errors.New("missing route fixtures")
	}
	var o observer
	defer o.close()
	if err := o.names(); err != nil {
		return "", err
	}
	if err := o.listen(local, policy.Direct); err != nil {
		return "", err
	}
	for _, e := range endpoints {
		if err := o.listen(e.sink, e.kind); err != nil {
			return "", err
		}
	}
	c, err := ephemeral()
	if err != nil {
		return "", err
	}
	config, err := c.server(local)
	if err != nil {
		return "", err
	}
	server, err := start("sing-box", config, endpoints[0].port)
	if err != nil {
		return "", fmt.Errorf("TLS fixture: %w", err)
	}
	defer server.Close()
	var tcpCount, udpCount, denied int
	for _, trial := range []struct {
		mode  policy.Mode
		trust string
	}{{policy.Selective, "valid"}, {policy.Smart, "valid"}, {policy.Global, "valid"}, {policy.Smart, "mismatch"}, {policy.Smart, "untrusted"}} {
		p := plan(trial.mode)
		config, err := c.client(engine, p, trial.trust)
		if err != nil {
			return "", err
		}
		client, err := start(engine, config, clientPort)
		if err != nil {
			return "", fmt.Errorf("%s client: %w", trial.mode, err)
		}
		err = func() error {
			defer client.Close()
			for _, tc := range inputs {
				want := tc.Smart
				if trial.mode == policy.Selective {
					want = tc.Selective
				} else if trial.mode == policy.Global {
					want = tc.Global
				}
				if want == "" {
					continue
				}
				if path(p.Explain(policy.Flow{App: "Fixture", Host: tc.Host})) != want {
					return fmt.Errorf("%s prediction disagrees for %s", trial.mode, tc.Host)
				}
				if trial.trust != "valid" {
					if tc.Host != "news.example" && tc.Host != "pin.example" && tc.Host != "127.0.0.1" {
						continue
					}
					if want != policy.Direct {
						want = policy.Reject
					}
				}
				if err := o.check(clientPort, engine, tc.Host, want, false); err != nil {
					return fmt.Errorf("%s %s TCP %s: %w", trial.mode, trial.trust, tc.Host, err)
				}
				tcpCount++
				if want == policy.Reject {
					denied++
				}
				if tc.UDP && trial.trust == "valid" {
					if err := o.check(clientPort, engine, tc.Host, want, true); err != nil {
						return fmt.Errorf("%s UDP %s: %w", trial.mode, tc.Host, err)
					}
					udpCount++
				}
			}
			return nil
		}()
		if err != nil {
			return "", err
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.dns) == 0 {
		return "", errors.New("DNS observer received no positive control")
	}
	for _, q := range o.dns {
		if q == "peer" || strings.HasSuffix(q, ".ts.net") || strings.HasSuffix(q, ".team.example") {
			return "", errors.New("private DNS escaped")
		}
	}
	return fmt.Sprintf("%s: %d TCP (%d blocked), %d UDP. Three modes, Trojan, AnyTLS, trusted and rejected identities, private DNS checks passed.", engine, tcpCount, denied, udpCount), nil
}
