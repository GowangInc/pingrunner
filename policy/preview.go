package policy

import (
	"errors"
	"maps"
	"slices"
	"strings"
)

// Session serializes UI commands on the host's event loop. A preview token is
// one-use and is invalidated by every fact change, not just by user edits.
type Session struct {
	Active     Plan
	Generation uint64
	previous   *Preferences
	pending    *Preferences
	serial     uint64
}

type Edit struct {
	Kind  string `json:"kind"`
	Value string `json:"value,omitempty"`
	Rule  Rule   `json:"rule,omitempty"`
	Index *int   `json:"index,omitempty"`
}

func (s *Session) Preview(revision uint64, edit Edit) (Plan, uint64, error) {
	s.pending = nil
	if revision != s.Generation {
		return Plan{}, 0, ErrStale
	}
	p := s.Active
	value := edit.Value
	switch edit.Kind {
	case "select":
		if !p.targetOK(value) || !strings.Contains(value, ":") {
			return Plan{}, 0, ErrTarget
		}
		p.Selection = value
	case "power":
		p.Enabled = !p.Enabled
	case "mode":
		if Mode(value) != Smart && Mode(value) != Selective && Mode(value) != Global {
			return Plan{}, 0, ErrInvalid
		}
		p.Mode = Mode(value)
	case "coverage":
		if p.Coverage == "android" || value != "proxy" && value != "tun" {
			return Plan{}, 0, ErrInvalid
		}
		p.Coverage = value
	case "region":
		if !p.targetOK("region:" + value) {
			return Plan{}, 0, ErrInvalid
		}
		p.Regions = maps.Clone(p.Regions)
		p.Regions[value] = !p.Regions[value]
	case "star":
		server, ok := p.Server(value)
		if !ok || server.Exclusion != "" {
			return Plan{}, 0, ErrTarget
		}
		p.Stars = maps.Clone(p.Stars)
		p.Stars[value] = !p.Favorite(server)
	case "remove", "rule":
		if edit.Index != nil && (*edit.Index < 0 || *edit.Index >= len(p.Rules)) {
			return Plan{}, 0, ErrInvalid
		}
		p.Rules = slices.Clone(p.Rules)
		if edit.Kind == "remove" {
			if edit.Index == nil {
				return Plan{}, 0, ErrInvalid
			}
			i := *edit.Index
			p.Rules = slices.Delete(p.Rules, i, i+1)
		} else {
			rule, err := Normalize(edit.Rule)
			if err != nil {
				return Plan{}, 0, err
			}
			if !p.targetOK(rule.Via) {
				return Plan{}, 0, ErrTarget
			}
			if edit.Index == nil {
				p.Rules = append(p.Rules, rule)
			} else {
				p.Rules[*edit.Index] = rule
			}
			if err := p.ValidateRules(p.Rules); err != nil {
				return Plan{}, 0, err
			}
		}
	case "undo":
		if s.previous == nil {
			return Plan{}, 0, errors.New("No previous settings in this session.")
		}
		p.Preferences = *s.previous
	default:
		return Plan{}, 0, ErrInvalid
	}
	s.serial++
	s.pending = &p.Preferences
	return p, s.serial, nil
}

func (s *Session) Apply(id uint64) error {
	if s.pending == nil || id != s.serial {
		return ErrStale
	}
	old := s.Active.Preferences
	s.previous = &old
	s.Active.Preferences = *s.pending
	s.pending = nil
	s.Generation++
	return nil
}

func (s *Session) CanUndo() bool { return s.previous != nil }

func (s *Session) Cancel() { s.pending = nil }

// Update replaces observations and the current inventory, never user intent.
// Old preferences continue to be checked against this inventory after Undo.
func (s *Session) Update(servers []Server, network Network) {
	s.pending = nil
	s.Active.Servers, s.Active.Network = servers, network
	s.Generation++
}
