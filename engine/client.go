//go:build pingrunner

package engine

import (
	"context"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"io"
	"pingrunner/updates"
	"strings"
	"sync"
	"time"

	"pingrunner/policy"
)

const Port = 9368
const MaxRequest = 5 << 20
const AppVersion = updates.Version

// Native requests are serialized. Packet dispatch takes an immutable plan
// under mu and releases it before dialing, resolving or relaying any bytes.
type Client struct {
	control         sync.Mutex
	mu              sync.Mutex
	mobile          bool
	vault           cipher.AEAD
	session         policy.Session
	saved           snapshot
	profile         *policy.Profile
	pool            *pool
	protect         protectFunc
	running         io.Closer
	totals          *traffic
	peers           peerLink
	peerStatus      string
	incoming        uint16
	started         int64
	events          []event
	sequence        uint64
	auto            bool
	testCancel      context.CancelFunc
	round           uint64
	finished, total int
	lastTest        int64
	nextTest        time.Time
	failures        int
}

func New(mobile bool) *Client { return &Client{mobile: mobile} }

type request struct {
	Version   int         `json:"version"`
	Op        string      `json:"op"`
	Revision  uint64      `json:"revision"`
	ID        uint64      `json:"id"`
	Edit      policy.Edit `json:"edit"`
	Flow      policy.Flow `json:"flow"`
	Payload   string      `json:"payload"`
	Unmetered bool        `json:"unmetered"`
}

type displayServer struct {
	policy.Server
	Favorite bool `json:"favorite"`
	Pin      bool `json:"pin"`
}

type view struct {
	policy.Preferences
	Version     string            `json:"version"`
	Mobile      bool              `json:"mobile"`
	Running     bool              `json:"running"`
	Tailscale   string            `json:"tailscale,omitempty"`
	Incoming    uint16            `json:"incoming,omitempty"`
	Persistent  bool              `json:"persistent"`
	Refreshable bool              `json:"refreshable"`
	Expired     bool              `json:"expired"`
	Expires     int64             `json:"expires"`
	Port        int               `json:"port"`
	Started     int64             `json:"started"`
	Undo        bool              `json:"undo"`
	Servers     []displayServer   `json:"servers"`
	Leaders     map[string]string `json:"leaders"`
	Current     policy.Decision   `json:"current"`
	RuleCount   int               `json:"ruleCount"`
	Auto        bool              `json:"auto"`
	Classic     bool              `json:"classic"`
	Testing     bool              `json:"testing"`
	Finished    int               `json:"finished"`
	Total       int               `json:"total"`
	LastTest    int64             `json:"lastTest"`
	Events      []event           `json:"events,omitempty"`
	Sequence    uint64            `json:"sequence"`
}

type change struct {
	Host   string          `json:"host"`
	Before policy.Decision `json:"before"`
	After  policy.Decision `json:"after"`
}

type response struct {
	Version   int              `json:"version"`
	Revision  uint64           `json:"revision"`
	State     *view            `json:"state,omitempty"`
	Proposed  *view            `json:"proposed,omitempty"`
	Changes   []change         `json:"changes,omitempty"`
	PreviewID uint64           `json:"previewId,omitempty"`
	Answer    *policy.Decision `json:"answer,omitempty"`
	Error     string           `json:"error,omitempty"`
	Save      string           `json:"save,omitempty"`
}

func (c *Client) expired() bool { return c.saved.Expires > 0 && time.Now().Unix() >= c.saved.Expires }

func (c *Client) display(p policy.Plan) *view {
	v := &view{Version: AppVersion, Preferences: p.Preferences, Mobile: c.mobile, Running: c.running != nil, Persistent: c.mobile || c.vault != nil, Refreshable: c.saved.Link != "", Expires: c.saved.Expires, Expired: c.expired(), Port: Port, Started: c.started, Undo: c.session.CanUndo(),
		Servers: make([]displayServer, 0, len(p.Servers)), Leaders: make(map[string]string), RuleCount: len(p.Provider), Auto: c.auto, Testing: c.testCancel != nil, Finished: c.finished, Total: c.total, LastTest: c.lastTest, Events: c.events, Sequence: c.sequence}
	v.Tailscale, v.Incoming = c.peerStatus, c.incoming
	v.Classic = c.saved.Classic
	if v.Rules == nil {
		v.Rules = []policy.Rule{}
	}
	if v.Expired {
		p.Enabled = false
	}
	v.Current = p.Resolve(policy.Default, "Default server")
	for _, s := range p.Servers {
		v.Servers = append(v.Servers, displayServer{s, p.Favorite(s), c.profile.Nodes[s.ID].Fingerprint != ""})
		if _, ok := v.Leaders[s.Region]; !ok {
			v.Leaders[s.Region] = p.Fastest(s.Region)
		}
	}
	return v
}

func (c *Client) reply(r response, err error) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	r.Version, r.Revision = 1, c.session.Generation
	if err != nil {
		r.Error = err.Error()
	}
	r.State = c.display(c.session.Active)
	data, _ := json.Marshal(r)
	return string(data)
}

func (c *Client) Request(text string) string {
	c.control.Lock()
	defer c.control.Unlock()
	var q request
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if len(text) > MaxRequest || dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF || q.Version != 1 {
		return c.reply(response{}, errDenied)
	}
	r, err := c.command(q)
	return c.reply(r, err)
}

func (c *Client) command(q request) (response, error) {
	var r response
	switch q.Op {
	case "unlock":
		return r, c.unlock(q.Payload)
	case "file", "link", "verge", "refresh", "restore":
		if q.Op != "refresh" && c.running != nil {
			return r, errors.New("Stop routing before replacing this profile.")
		}
		s, err := c.load(q.Op, q.Payload)
		if err != nil {
			return r, err
		}
		if err = c.install(s, q.Op); err != nil {
			return r, err
		}
		if q.Op != "restore" {
			r.Save = c.save()
		}
		return r, nil
	case "start":
		if c.mobile {
			return r, errDenied
		}
		return r, c.start(context.Background(), nil)
	case "stop":
		return r, c.stop()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if q.Op == "state" {
		if c.auto && c.testCancel == nil && !c.expired() && (!c.mobile || q.Unmetered) && !time.Now().Before(c.nextTest) {
			if c.beginTest("") != nil {
				c.auto = false
			}
		}
		return r, nil
	}
	if c.profile == nil {
		return r, errors.New("Import a subscription or profile first.")
	}
	s := &c.session
	switch q.Op {
	case "test":
		return r, c.beginTest(q.Edit.Value)
	case "appearance":
		c.saved.Classic = !c.saved.Classic
		r.Save = c.save()
	case "auto":
		c.auto = !c.auto
		c.nextTest = time.Time{}
		if !c.auto {
			c.cancelTest()
		}
	case "preview":
		if q.Edit.Kind == "coverage" || q.Edit.Kind == "power" || q.Edit.Rule.Via == "gateway" {
			return r, errDenied
		}
		if q.Edit.Kind == "rule" && q.Edit.Index == nil && len(s.Active.Rules) >= 128 {
			return r, errors.New("Remove a route before adding another.")
		}
		proposed, id, err := s.Preview(q.Revision, q.Edit)
		if err != nil {
			return r, err
		}
		r.Proposed, r.PreviewID = c.display(proposed), id
		r.Proposed.Events = nil
		active := s.Active
		if c.expired() {
			active.Enabled, proposed.Enabled = false, false
		}
		for _, e := range c.events {
			before, after := active.Explain(e.Flow), proposed.Explain(e.Flow)
			if before != after {
				r.Changes = append(r.Changes, change{e.Host, before, after})
			}
		}
	case "apply":
		if q.Revision != s.Generation {
			return r, policy.ErrStale
		}
		if err := s.Apply(q.ID); err != nil {
			return r, err
		}
		r.Save = c.save()
	case "cancel":
		s.Cancel()
	case "explain":
		p := s.Active
		if c.expired() {
			p.Enabled = false
		}
		d := p.Explain(q.Flow)
		r.Answer = &d
	default:
		return r, errDenied
	}
	return r, nil
}

// Only the native VPN service can supply a platform context. Web messages
// cannot create a TUN, impersonate the service, or request a private socket.
func (c *Client) StartMobile(ctx context.Context, protect func(int) error) string {
	c.control.Lock()
	defer c.control.Unlock()
	if !c.mobile || protect == nil {
		return c.reply(response{}, errDenied)
	}
	return c.reply(response{}, c.start(ctx, protect))
}

func (c *Client) start(ctx context.Context, protect protectFunc) error {
	c.mu.Lock()
	if c.running != nil || c.profile == nil || c.expired() || c.session.Active.Resolve(policy.Default, "").Blocked {
		c.mu.Unlock()
		return errors.New("Choose an available server and check subscription expiry before starting.")
	}
	if c.mobile {
		if err := c.replacePool(protect); err != nil {
			c.mu.Unlock()
			return err
		}
		c.totals = new(traffic)
	}
	c.mu.Unlock()
	instance, err := c.openEngine(ctx, Port)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if c.mobile {
			c.replacePool(nil)
			return errors.New("Android could not open the VPN. Check VPN permission and network availability.")
		}
		return errors.New("Could not open the local proxy. Check whether another app is using port 9368.")
	}
	c.running, c.started = instance, time.Now().Unix()
	return nil
}

func (c *Client) replacePool(protect protectFunc) error {
	next, err := makePool(c.profile.Nodes, protect)
	if err != nil {
		return err
	}
	c.cancelTest()
	c.pool.release(true)
	c.pool, c.protect = next, protect
	return nil
}

func (c *Client) disconnectPeers() {
	c.mu.Lock()
	old := c.peers
	c.peers, c.peerStatus, c.incoming = nil, "", 0
	if c.session.Active.Network.Tailnet {
		network := c.session.Active.Network
		network.Tailnet = false
		c.session.Update(c.session.Active.Servers, network)
	}
	c.mu.Unlock()
	if old != nil {
		old.close()
	}
}

func (c *Client) stop() error {
	c.disconnectPeers()
	c.mu.Lock()
	old := c.running
	c.running, c.started, c.auto = nil, 0, false
	c.cancelTest()
	c.mu.Unlock()
	if old == nil {
		return nil
	}
	err := old.Close()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.replacePool(nil) != nil || err != nil {
		return errors.New("The engine reported a shutdown error. Check the network settings.")
	}
	return nil
}

func (c *Client) Close() {
	c.control.Lock()
	defer c.control.Unlock()
	c.disconnectPeers()
	c.mu.Lock()
	c.cancelTest()
	old, p := c.running, c.pool
	c.running, c.pool = nil, nil
	c.mu.Unlock()
	if old != nil {
		old.Close()
	}
	if p != nil {
		p.release(true)
	}
}
