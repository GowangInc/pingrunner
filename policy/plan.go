package policy

import (
	"net/netip"
	"regexp"
	"strings"
	"unicode"
)

var (
	carrier     = netip.MustParsePrefix("100.64.0.0/10")
	tail6       = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
	domainLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

func hostName(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

func validName(s string) bool {
	if len(s) > 253 || strings.Trim(s, "0123456789.") == "" {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if !domainLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func suffix(host, name string) bool {
	return host == name || strings.HasSuffix(host, "."+name)
}

func (n Network) classify(host string, addr netip.Addr) string {
	if host != "" {
		if suffix(host, "ts.net") || suffix(host, "beta.tailscale.net") {
			return Private
		}
		for _, name := range n.PrivateNames {
			if suffix(host, hostName(name)) {
				return Private
			}
		}
		if !strings.Contains(host, ".") && host != "localhost" {
			return Private
		}
		for _, name := range []string{"local", "localhost", "home.arpa", "lan", "internal", "in-addr.arpa", "ip6.arpa"} {
			if suffix(host, name) {
				return "local"
			}
		}
	}
	if addr.IsValid() {
		addr = addr.Unmap()
		if carrier.Contains(addr) || tail6.Contains(addr) {
			return Private
		}
		for _, prefix := range n.PrivateRanges {
			if prefix.Contains(addr) {
				return Private
			}
		}
		if addr.IsPrivate() || !addr.IsGlobalUnicast() {
			return "local"
		}
	}
	return ""
}

func validApp(name string) bool {
	return len(name) <= 96 && strings.IndexFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf) || strings.ContainsRune(`/\\:?#`, r)
	}) < 0
}

// Normalize rejects requests for file paths, URLs and ambiguous CIDRs at input.
func Normalize(rule Rule) (Rule, error) {
	rule.Match = strings.TrimSpace(rule.Match)
	rule.App = strings.TrimSpace(rule.App)
	if rule.Match == "" || !validApp(rule.App) || rule.NoResolve {
		return Rule{}, ErrInvalid
	}
	switch rule.Kind {
	case "app":
		if rule.App != "" || !validApp(rule.Match) {
			return Rule{}, ErrInvalid
		}
	case "domain", "suffix":
		rule.Match = hostName(rule.Match)
		if !validName(rule.Match) {
			return Rule{}, ErrInvalid
		}
	case "cidr":
		prefix, err := netip.ParsePrefix(rule.Match)
		if err != nil || prefix.Addr().Is4In6() || prefix != prefix.Masked() {
			return Rule{}, ErrInvalid
		}
		rule.Match = prefix.String()
	default:
		return Rule{}, ErrInvalid
	}
	return rule, nil
}

func (p Plan) ValidateRules(rules []Rule) error {
	type key struct{ kind, match, app string }
	seen := make(map[key]bool, len(rules))
	for _, r := range rules {
		n, err := Normalize(r)
		if err != nil || n != r {
			return ErrInvalid
		}
		k := key{r.Kind, r.Match, r.App}
		if seen[k] {
			return ErrConflict
		}
		seen[k] = true
	}
	return nil
}

func (r Rule) rank(host string, ip netip.Addr, app string) (int, bool) {
	if r.App != "" && app != "" && r.App != app {
		return 0, false
	}
	match, rank := false, 0
	switch r.Kind {
	case "app":
		match, rank = app == r.Match || app == "", 1
	case "domain":
		match, rank = host == r.Match, 600
	case "suffix":
		match, rank = suffix(host, r.Match), 300+len(r.Match)
	case "cidr":
		prefix, err := netip.ParsePrefix(r.Match)
		match, rank = err == nil && prefix.Contains(ip), 100+prefix.Bits()
	case "keyword":
		match, rank = strings.Contains(host, r.Match), 2
	case "match":
		match, rank = true, 1
	}
	if !match {
		return 0, false
	}
	if r.App != "" {
		rank = rank*2 + 1
	} else {
		rank *= 2
	}
	return rank, app == "" && (r.Kind == "app" || r.App != "")
}

// Explain predicts a decision, never claims to have observed a packet. Only an
// already-known address may satisfy an IP rule; this function never triggers DNS.
func (p Plan) Explain(f Flow) Decision {
	return p.Decide(f, nil, nil)
}

// Decide asks for address evidence only when an ordered provider rule needs
// it. Earlier no-resolve rules must not see the result of a later lookup.
func (p Plan) Decide(f Flow, lookup func(string) netip.Addr, inChina func(netip.Addr) bool) Decision {
	if f.Uncovered && p.Coverage == "proxy" {
		return Decision{Via: "uncovered", Reason: "This app ignores the system proxy. Its route is unknown."}
	}
	host := hostName(f.Host)
	ip, err := netip.ParseAddr(host)
	if err == nil {
		host = ""
	} else if host != "" && !validName(host) {
		return block("Enter a domain or IP address, not a URL.")
	}
	if f.Address != "" {
		known, err := netip.ParseAddr(f.Address)
		if err != nil || ip.IsValid() && ip != known {
			return block("Invalid destination address.")
		}
		ip = known
	}
	if host == "" && !ip.IsValid() || !validApp(f.App) {
		return block("Enter an application and a valid destination.")
	}
	ip = ip.Unmap()
	switch p.Network.classify(host, ip) {
	case Private:
		return p.Resolve(Private, "Private destination · before public rules")
	case "local":
		return p.Resolve(Direct, "Local network · never sent to a public proxy")
	}
	best, unknown := 0, 0
	var winner Rule
	for _, r := range p.Rules {
		if p.Mode == Global && r.Via != Direct && r.Via != Reject {
			continue
		}
		rank, ambiguous := r.rank(host, ip, f.App)
		if ambiguous {
			unknown = max(unknown, rank)
			continue
		}
		if rank > best {
			best, winner = rank, r
		} else if rank > 0 && rank == best && winner.Via != r.Via {
			return block(ErrConflict.Error())
		}
	}
	if unknown > 0 && unknown >= best {
		return block("Application identity is unknown. Cannot safely apply app rules.")
	}
	if best > 0 {
		return p.Resolve(winner.Via, "Your "+winner.Kind+" rule · "+winner.Match)
	}
	switch p.Mode {
	case Selective:
		return p.Resolve(Direct, "Selective · no matching exception")
	case Global:
		return p.Resolve(Default, "Global · all covered public traffic")
	case Smart:
		for _, r := range p.Provider {
			if (r.Kind == "cidr" || r.Kind == "geoip") && !ip.IsValid() {
				if r.NoResolve {
					continue
				}
				if lookup == nil {
					return block("This provider rule needs address or geographic evidence.")
				}
				ip = lookup(host).Unmap()
				if !ip.IsValid() || p.Network.classify("", ip) != "" {
					return block("No public address was available for this provider rule.")
				}
			}
			if r.Kind == "geoip" {
				if inChina == nil || r.Match != "cn" {
					return block("This provider rule needs geographic evidence.")
				}
				if inChina(ip) {
					return p.Resolve(r.Via, "Provider · country CN")
				}
				continue
			}
			if rank, _ := r.rank(host, ip, f.App); rank > 0 {
				return p.Resolve(r.Via, "Provider · "+r.Kind+" "+r.Match)
			}
		}
	}
	return block("The routing plan has no matching decision.")
}
