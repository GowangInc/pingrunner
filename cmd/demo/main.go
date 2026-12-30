// Offline fixture host. This package has no file, process or network operations.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"pingrunner/policy"
)

const protocol = 1

type request struct {
	Version  int         `json:"version"`
	Op       string      `json:"op"`
	Revision uint64      `json:"revision,omitempty"`
	ID       uint64      `json:"id,omitempty"`
	Value    string      `json:"value,omitempty"`
	Edit     policy.Edit `json:"edit,omitempty"`
	Flow     policy.Flow `json:"flow,omitempty"`
}

type displayServer struct {
	policy.Server
	Favorite bool `json:"favorite"`
}

type example struct {
	policy.Flow
	policy.Decision
}

type view struct {
	policy.Preferences
	Servers  []displayServer   `json:"servers"`
	Leaders  map[string]string `json:"leaders"`
	Round    int               `json:"round"`
	Examples []example         `json:"examples"`
	Current  policy.Decision   `json:"current"`
	Tailnet  bool              `json:"tailnet"`
	Gateway  bool              `json:"gateway"`
	Undo     bool              `json:"undo"`
	Doubled  bool              `json:"doubled"`
}

type response struct {
	Version   int              `json:"version"`
	Revision  uint64           `json:"revision"`
	PreviewID uint64           `json:"id,omitempty"`
	State     *view            `json:"state,omitempty"`
	Proposed  *view            `json:"proposed,omitempty"`
	Answer    *policy.Decision `json:"answer,omitempty"`
	Error     string           `json:"error,omitempty"`
}

type demo struct {
	s     policy.Session
	phone bool
	round int
}

// Two repeatable snapshots let the demo exercise changing regional winners
// without allowing the web view to supply measurements or network targets.
var samples = []struct {
	id, name, region, protocol, rate string
	ping, next                       int
}{
	{"sea", "Seattle 03", "US", "anytls", "1", 136, 158}, {"hk1", "Hong Kong 01", "HK", "anytls", "0.5", 38, 52},
	{"lax", "Los Angeles 02", "US", "trojan", "1", 152, 124}, {"hk4", "Hong Kong 04", "HK", "trojan", "1", 45, 34},
	{"tyo", "Tokyo 07", "JP", "anytls", "1", 61, 74}, {"sin", "Singapore 05", "SG", "trojan", "1", 89, 81},
	{"sfo", "San Francisco 09", "US", "trojan", "2", 112, 108}, {"hk8", "Hong Kong 08", "HK", "anytls", "2", 28, 25},
	{"lon", "London 01", "GB", "anytls", "1", 201, 213}, {"osa", "Osaka 12", "JP", "trojan", "0.5", 67, 59},
	{"tpe", "Taipei 06", "TW", "anytls", "1", 54, 49}, {"sel", "Seoul 10", "KR", "trojan", "1", 73, 80},
	{"lon5", "London 05", "GB", "trojan", "5", 187, 175}, {"nrt", "Tokyo 11", "JP", "trojan", "1", 0, 0},
}

func fixture(phone bool) policy.Plan {
	p := policy.Plan{
		Preferences: policy.Preferences{Mode: policy.Smart, Coverage: "proxy", Enabled: true, Selection: "fav:sea",
			Regions: map[string]bool{"US": true, "HK": true}, Stars: make(map[string]bool),
			Rules: []policy.Rule{{Kind: "app", Match: "ChatGPT", Via: "region:US"}, {Kind: "app", Match: "YouTube", Via: "region:HK"}, {Kind: "app", Match: "WeChat", Via: policy.Direct}},
		},
		Network:  policy.Network{Tailnet: true, Gateway: true},
		Provider: []policy.Rule{{Kind: "suffix", Match: "local.example", Via: policy.Direct}, {Kind: "match", Match: "default", Via: policy.Default}},
	}
	if phone {
		p.Mode = policy.Selective
		p.Coverage = "android"
		p.Selection = "fav:hk1"
	}
	for _, item := range samples {
		rate, why := policy.Billing(item.name, item.rate)
		p.Servers = append(p.Servers, policy.Server{ID: item.id, Name: item.name, Region: item.region, Protocol: item.protocol, Rate: rate, Exclusion: why, Delay: item.ping, Verified: item.id != "nrt", Eligible: item.id != "lon5", Online: item.ping > 0})
	}
	return p
}

var flows = []policy.Flow{
	{App: "ChatGPT", Host: "chat.example"}, {App: "YouTube", Host: "video.example"}, {App: "WeChat", Host: "social.example"},
	{App: "Plex", Host: "media.ts.net"}, {App: "Browser", Host: "news.example"}, {App: "Browser", Host: "local.example"},
	{App: "Terminal", Host: "tools.example", Uncovered: true}, {App: "Browser", Host: "printer.local"},
}

func (d *demo) display(p policy.Plan) *view {
	v := &view{Preferences: p.Preferences, Tailnet: p.Network.Tailnet, Gateway: p.Network.Gateway, Undo: d.s.CanUndo(), Current: p.Resolve(policy.Default, "Default server"), Leaders: make(map[string]string), Round: d.round}
	for _, s := range p.Servers {
		favorite := p.Favorite(s)
		v.Servers = append(v.Servers, displayServer{s, favorite})
		if _, seen := v.Leaders[s.Region]; favorite && !seen {
			v.Leaders[s.Region] = p.Fastest(s.Region)
		}
		if s.ID == "sea" && s.Rate == "2" {
			v.Doubled = true
		}
	}
	for _, f := range flows {
		v.Examples = append(v.Examples, example{f, p.Explain(f)})
	}
	return v
}

func (d *demo) do(r request) (response, error) {
	var out response
	if r.Version != protocol {
		return out, errors.New("This interface needs a matching policy version.")
	}
	if r.Op != "state" && r.Revision != d.s.Generation {
		return out, policy.ErrStale
	}
	switch r.Op {
	case "state":
	case "preview":
		p, id, err := d.s.Preview(r.Revision, r.Edit)
		if err != nil {
			return out, err
		}
		out.Proposed = d.display(p)
		out.PreviewID = id
	case "apply":
		if err := d.s.Apply(r.ID); err != nil {
			return out, err
		}
	case "cancel":
		d.s.Cancel()
	case "explain":
		decision := d.s.Active.Explain(r.Flow)
		out.Answer = &decision
	case "latency":
		p := d.s.Active
		if !slices.ContainsFunc(p.Servers, p.Favorite) {
			return out, errors.New("Choose a favorite first.")
		}
		d.round++
		for i, s := range p.Servers {
			if !p.Favorite(s) || !s.Online || !s.Verified {
				continue
			}
			p.Servers[i].Delay = samples[i].ping
			if d.round%2 == 1 {
				p.Servers[i].Delay = samples[i].next
			}
		}
		d.s.Update(p.Servers, p.Network)
	case "scenario":
		p := d.s.Active
		switch {
		case r.Value == "tailnet":
			p.Network.Tailnet = !p.Network.Tailnet
		case r.Value == "gateway":
			p.Network.Gateway = !p.Network.Gateway
		case r.Value == "billing":
			p.Servers = slices.Clone(p.Servers)
			server := &p.Servers[0]
			rate := "2"
			if server.Rate == "2" {
				rate = "1"
			}
			server.Rate, server.Exclusion = policy.Billing(server.Name, rate)
		case strings.HasPrefix(r.Value, "offline:"):
			id := strings.TrimPrefix(r.Value, "offline:")
			i := slices.IndexFunc(p.Servers, func(s policy.Server) bool { return s.ID == id && s.Verified })
			if i < 0 {
				return out, policy.ErrTarget
			}
			p.Servers = slices.Clone(p.Servers)
			p.Servers[i].Online = !p.Servers[i].Online
		default:
			return out, policy.ErrInvalid
		}
		d.s.Update(p.Servers, p.Network)
	case "reset":
		d.round = 0
		d.s = policy.Session{Active: fixture(d.phone), Generation: d.s.Generation + 1}
	default:
		return out, errors.New("Unknown operation.")
	}
	return out, nil
}

func (d *demo) handle(input string) string {
	var r request
	var out response
	decoder := json.NewDecoder(bytes.NewBufferString(input))
	decoder.DisallowUnknownFields()
	if len(input) > 4096 || decoder.Decode(&r) != nil || decoder.Decode(new(any)) != io.EOF {
		out.Error = "Unsupported request."
	} else {
		var err error
		out, err = d.do(r)
		if err != nil {
			out.Error = err.Error()
		}
	}
	out.Version = protocol
	out.Revision = d.s.Generation
	if out.Answer == nil && out.Proposed == nil {
		out.State = d.display(d.s.Active)
	}
	data, _ := json.Marshal(out)
	return string(data)
}
