// Package policy evaluates a local routing plan. It never performs DNS or network I/O.
package policy

import (
	"errors"
	"net/netip"
	"strings"
)

type Mode string

const (
	Selective Mode = "Selective"
	Smart     Mode = "Smart"
	Global    Mode = "Global"
	Direct         = "direct"
	Private        = "tailnet"
	Reject         = "reject"
	Default        = "default"
)

// Server is the display-safe portion of an entry. Neither endpoint nor password belongs here.
type Server struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Region    string `json:"region"`
	Protocol  string `json:"protocol"`
	Rate      string `json:"rate"`
	Exclusion string `json:"exclusion,omitempty"`
	Delay     int    `json:"delay"`
	Verified  bool   `json:"verified"`
	Eligible  bool   `json:"eligible"`
	Online    bool   `json:"online"`
}

type Rule struct {
	Kind      string `json:"kind"`
	Match     string `json:"match"`
	App       string `json:"app,omitempty"`
	Via       string `json:"via"`
	NoResolve bool   `json:"noResolve,omitempty"`
}

type Flow struct {
	App       string `json:"app"`
	Host      string `json:"host"`
	Address   string `json:"address,omitempty"`
	Uncovered bool   `json:"uncovered,omitempty"`
}

type Decision struct {
	Via     string `json:"via"`
	Server  string `json:"server,omitempty"`
	Reason  string `json:"reason"`
	Blocked bool   `json:"blocked"`
}

// Preferences can be undone. Provider facts and network availability cannot.
type Preferences struct {
	Mode      Mode            `json:"mode"`
	Coverage  string          `json:"coverage"`
	Enabled   bool            `json:"enabled"`
	Selection string          `json:"selection"`
	Regions   map[string]bool `json:"regions"`
	Stars     map[string]bool `json:"stars"`
	Rules     []Rule          `json:"rules"`
}

type Network struct {
	Tailnet       bool
	Gateway       bool
	PrivateNames  []string
	PrivateRanges []netip.Prefix
}

type Plan struct {
	Preferences
	Servers  []Server
	Provider []Rule
	Network  Network
}

func (p Plan) Server(id string) (Server, bool) {
	for _, s := range p.Servers {
		if s.ID == id {
			return s, true
		}
	}
	return Server{}, false
}

func (p Plan) Favorite(s Server) bool {
	if s.Exclusion != "" {
		return false
	}
	if star, ok := p.Stars[s.ID]; ok {
		return star
	}
	return p.Regions[s.Region]
}

func (p Plan) targetOK(via string) bool {
	kind, value, found := strings.Cut(via, ":")
	if !found {
		return via == Default || via == Direct || via == Reject || via == "gateway"
	}
	switch kind {
	case "region":
		for _, s := range p.Servers {
			if s.Region == value && value != "" {
				return true
			}
		}
	case "fav", "server":
		s, ok := p.Server(value)
		return ok && s.Verified && (kind != "fav" || p.Favorite(s))
	}
	return false
}

var (
	ErrTarget   = errors.New("Choose an available destination.")
	ErrConflict = errors.New("Two rules for the same traffic disagree. Edit the existing rule.")
	ErrInvalid  = errors.New("Check the application, domain or network range.")
	ErrStale    = errors.New("This preview has expired. Preview the change again.")
)
