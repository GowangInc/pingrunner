package policy

import (
	"regexp"
	"strconv"
	"strings"
)

var multiplier = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*[x×✕倍]|[x×✕]\s*([0-9]+(?:\.[0-9]+)?)`)

// Billing reads explicit tokens, not server numbers. A conflicting provider field
// quarantines the entry even if neither value would independently be excluded.
func Billing(name, supplied string) (string, string) {
	name = strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' {
			return r - '！' + '!'
		}
		if r == '　' || r == '\u00a0' {
			return ' '
		}
		return r
	}, name)
	var first string
	conflict := false
	add := func(value string) {
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || n <= 0 || n > 10000 || n != n {
			conflict = true
			return
		}
		v := strconv.FormatFloat(n, 'f', -1, 64)
		if first == "" {
			first = v
		} else if first != v {
			conflict = true
		}
	}
	if supplied != "" {
		add(supplied)
	}
	for _, m := range multiplier.FindAllStringSubmatchIndex(name, -1) {
		// The x in a word such as "Phoenix 02" is not a multiplier.
		isWord := func(c byte) bool {
			return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.'
		}
		if m[0] > 0 && isWord(name[m[0]-1]) || m[1] < len(name) && isWord(name[m[1]]) {
			continue
		}
		if m[2] >= 0 {
			add(name[m[2]:m[3]])
		} else {
			add(name[m[4]:m[5]])
		}
	}
	if conflict {
		return "?", "Conflicting billing rates. Review this entry in All Servers."
	}
	if first == "" {
		first = "1"
	}
	if first == "2" {
		return first, "2× servers cannot be added to Favorites."
	}
	return first, ""
}

var regions = []struct {
	code    string
	pattern *regexp.Regexp
}{
	{"US", regexp.MustCompile(`(?i)美国|美國|美西|美东|美東|洛杉矶|\bUSA?\b|United States|\x{1F1FA}\x{1F1F8}`)},
	{"HK", regexp.MustCompile(`(?i)香港|港岛|\bHK\b|Hong ?Kong|\x{1F1ED}\x{1F1F0}`)},
	{"JP", regexp.MustCompile(`(?i)日本|\bJP\b|Japan|\x{1F1EF}\x{1F1F5}`)},
	{"SG", regexp.MustCompile(`(?i)新加坡|狮城|\bSG\b|Singapore|\x{1F1F8}\x{1F1EC}`)},
	{"TW", regexp.MustCompile(`(?i)台湾|台灣|\bTW\b|Taiwan|\x{1F1F9}\x{1F1FC}`)},
	{"KR", regexp.MustCompile(`(?i)韩国|韓國|\bKR\b|Korea|\x{1F1F0}\x{1F1F7}`)},
	{"GB", regexp.MustCompile(`(?i)英国|英國|\b(UK|GB)\b|United Kingdom|\x{1F1EC}\x{1F1E7}`)},
}

func RegionHint(name string) string {
	var result string
	for _, r := range regions {
		if r.pattern.MatchString(name) {
			if result != "" {
				return ""
			}
			result = r.code
		}
	}
	return result
}

// Fastest reports the same regional winner for the list and automatic routes.
// Equal measurements retain provider order. A pin is never part of this choice.
func (p Plan) Fastest(region string) string {
	return p.regionalServer(region, false)
}

// Only the default connection may start on an untested favorite. Never
// publish it as a measured winner or use it for a separate regional rule.
func (p Plan) regionalServer(region string, allowUntested bool) string {
	var best Server
	for _, s := range p.Servers {
		if region == "" || s.Region != region || !s.Verified || !s.Eligible || !s.Online || !p.Favorite(s) {
			continue
		}
		if s.Delay <= 0 {
			if allowUntested && best.ID == "" {
				best = s
			}
			continue
		}
		if best.Delay <= 0 || s.Delay < best.Delay {
			best = s
		}
	}
	return best.ID
}

func (p Plan) Resolve(via, reason string) Decision {
	isDefault := via == Default
	if isDefault {
		via = p.Selection
	}
	if via == Direct {
		return Decision{Via: Direct, Reason: reason}
	}
	if via == Private {
		if !p.Network.Tailnet {
			return block("Tailnet unavailable. Private traffic stays blocked.")
		}
		return Decision{Via: Private, Reason: reason}
	}
	if via == Reject {
		return block(reason)
	}
	if !p.Enabled {
		return block("Subscription paused. No automatic bypass.")
	}
	if via == "gateway" {
		if !p.Network.Gateway || !p.Network.Tailnet {
			return block("Private gateway unavailable.")
		}
		return Decision{Via: via, Reason: reason}
	}
	kind, key, _ := strings.Cut(via, ":")
	switch kind {
	case "region":
		id := p.regionalServer(key, isDefault)
		if id == "" {
			return block("No verified, reachable favorites in this region.")
		}
		return Decision{Via: via, Server: id, Reason: reason}
	case "fav", "server":
		s, found := p.Server(key)
		if !found || !s.Online || !s.Verified || kind == "fav" && !p.Favorite(s) {
			return block("Pinned server unavailable. Choose another server.")
		}
		return Decision{Via: via, Server: s.ID, Reason: reason}
	default:
		return block("Route not available on this device.")
	}
}

func block(reason string) Decision { return Decision{Via: Reject, Reason: reason, Blocked: true} }
