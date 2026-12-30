package policy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"net/url"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

const MaxProfile = 2 << 20

var ErrProfile = errors.New("Unsupported or malformed profile. Keep the previous settings.")

// Document is also used for the local client index. Never emit a parser error:
// input fragments can contain the very credential being protected.
func Document(reader io.Reader) (*yaml.Node, error) {
	data, err := io.ReadAll(io.LimitReader(reader, MaxProfile+1))
	if err != nil || len(data) > MaxProfile {
		return nil, ErrProfile
	}
	var doc, extra yaml.Node
	d := yaml.NewDecoder(bytes.NewReader(data))
	if d.Decode(&doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || d.Decode(&extra) != io.EOF {
		return nil, ErrProfile
	}
	remaining := 100000
	var check func(*yaml.Node, int) bool
	check = func(node *yaml.Node, depth int) bool {
		remaining--
		if depth > 24 || remaining < 0 || node.Anchor != "" || node.Kind == yaml.AliasNode || node.Style&yaml.TaggedStyle != 0 || len(node.Value) > 8192 {
			return false
		}
		if node.Kind == yaml.MappingNode {
			seen := make(map[string]bool, len(node.Content)/2)
			for i := 0; i < len(node.Content); i += 2 {
				k := node.Content[i]
				if k.Kind != yaml.ScalarNode || k.Tag != "!!str" || seen[k.Value] || k.Value == "<<" {
					return false
				}
				seen[k.Value] = true
			}
		}
		for _, child := range node.Content {
			if !check(child, depth+1) {
				return false
			}
		}
		return true
	}
	root := doc.Content[0]
	if !check(root, 0) {
		return nil, ErrProfile
	}
	return root, nil
}

type entry struct {
	Name        string   `yaml:"name"`
	Protocol    string   `yaml:"type"`
	Endpoint    string   `yaml:"server"`
	Port        uint16   `yaml:"port"`
	SNI         string   `yaml:"sni"`
	Fingerprint string   `yaml:"fingerprint"`
	Client      string   `yaml:"client-fingerprint"`
	ALPN        []string `yaml:"alpn"`
	Skip        bool     `yaml:"skip-cert-verify"`
	UDP         bool     `yaml:"udp"`
	MinIdle     int      `yaml:"min-idle-session"`
	Rate        string   `yaml:"rate"`
}

type group struct {
	Name    string   `yaml:"name"`
	Type    string   `yaml:"type"`
	Members []string `yaml:"proxies"`
	URL     string   `yaml:"url"`
}

// Inventory is a read-only compatibility report, not a runnable engine config.
// It deliberately contains no credentials or raw protocol settings.
type Inventory struct {
	Servers                                                           []Server
	Groups, Rules, Geographic, NoResolve, Skipped, Pinned, Collisions int
	DNS, Sniffer                                                      bool
}

func fields(n *yaml.Node, allowed string) (map[string]*yaml.Node, error) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, ErrProfile
	}
	result := make(map[string]*yaml.Node, len(n.Content)/2)
	for i := 0; i < len(n.Content); i += 2 {
		key := n.Content[i].Value
		if !strings.Contains(" "+allowed+" ", " "+key+" ") || strings.Contains(key, " ") {
			return nil, ErrProfile
		}
		result[key] = n.Content[i+1]
	}
	return result, nil
}

func cleanLabel(s string) bool {
	return len(s) > 0 && len(s) <= 256 && strings.TrimSpace(s) == s && !strings.Contains(s, ",") && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) < 0
}

func PublicHost(s string) bool {
	if addr, err := netip.ParseAddr(s); err == nil {
		return (Network{}).classify("", addr) == ""
	}
	return validName(hostName(s)) && (Network{}).classify(hostName(s), netip.Addr{}) == ""
}

func (e entry) identity() string {
	// Labels and prices change. Transport changes must never silently inherit a pin.
	e.Name, e.Rate = "", ""
	e.Endpoint, e.SNI = hostName(e.Endpoint), hostName(e.SNI)
	e.Fingerprint = strings.ToLower(e.Fingerprint)
	b, _ := json.Marshal(e)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:16])
}

// Transport is native-only. The web view gets Server, never a Transport.
type Transport struct {
	entry      `json:"-"`
	Credential string `json:"-"`
}

type Profile struct {
	Inventory
	Nodes    map[string]Transport `json:"-"`
	Provider []Rule               `json:"-"`
}

func Inspect(reader io.Reader) (Inventory, error) {
	return parse(reader, nil)
}

// OpenProfile compiles only supported proxy fields and rules. Client settings
// (listeners, DNS, sniffing and test URLs) never become engine configuration.
func OpenProfile(reader io.Reader) (Profile, error) {
	p := Profile{Nodes: make(map[string]Transport)}
	inv, err := parse(reader, &p)
	if err != nil {
		return Profile{}, err
	}
	p.Inventory = inv
	return p, nil
}

func parse(reader io.Reader, live *Profile) (Inventory, error) {
	doc, err := Document(reader)
	if err != nil {
		return Inventory{}, err
	}
	root, err := fields(doc, "proxies proxy-groups rules mixed-port allow-lan mode log-level unified-delay tcp-concurrent dns sniffer ipv6")
	if err != nil {
		return Inventory{}, err
	}
	for _, key := range []string{"proxies", "proxy-groups", "rules"} {
		if root[key] == nil || root[key].Kind != yaml.SequenceNode || len(root[key].Content) == 0 {
			return Inventory{}, ErrProfile
		}
	}
	inv := Inventory{DNS: root["dns"] != nil, Sniffer: root["sniffer"] != nil}
	if inv.DNS {
		if _, err := fields(root["dns"], "default-nameserver enable enhanced-mode fake-ip-filter fake-ip-range fake-ip-range6 ipv6 listen nameserver proxy-server-nameserver respect-rules use-hosts"); err != nil {
			return Inventory{}, err
		}
	}
	if inv.Sniffer {
		if _, err := fields(root["sniffer"], "enable force-dns-mapping override-destination parse-pure-ip skip-domain sniff"); err != nil {
			return Inventory{}, err
		}
	}
	known := map[string]bool{"DIRECT": true, "REJECT": true, "REJECT-DROP": true}
	ids := make(map[string]int)
	for _, n := range root["proxies"].Content {
		m, err := fields(n, "name type server port password sni fingerprint client-fingerprint alpn skip-cert-verify udp min-idle-session rate")
		var e entry
		if err != nil || m["password"] == nil || m["password"].Tag != "!!str" || m["password"].Value == "" || n.Decode(&e) != nil || !cleanLabel(e.Name) || known[e.Name] || !PublicHost(e.Endpoint) || e.Port == 0 || e.MinIdle < 0 || e.Protocol != "trojan" && e.Protocol != "anytls" {
			return Inventory{}, ErrProfile
		}
		if e.SNI != "" && !PublicHost(e.SNI) {
			return Inventory{}, ErrProfile
		}
		if e.Fingerprint != "" {
			b, err := hex.DecodeString(e.Fingerprint)
			if err != nil || len(b) != sha256.Size {
				return Inventory{}, ErrProfile
			}
			inv.Pinned++
		} else if e.Skip {
			inv.Skipped++
		}
		known[e.Name] = true
		rate, reason := Billing(e.Name, e.Rate)
		id := e.identity()
		ids[id]++
		if live != nil {
			if len(inv.Servers) >= 512 || len(e.ALPN) > 16 || e.MinIdle > 16 {
				return Inventory{}, ErrProfile
			}
			live.Nodes[id] = Transport{e, m["password"].Value}
		}
		inv.Servers = append(inv.Servers, Server{ID: id, Name: e.Name, Protocol: e.Protocol, Region: RegionHint(e.Name), Rate: rate, Exclusion: reason})
	}
	groups := make(map[string]group)
	for _, n := range root["proxy-groups"].Content {
		_, err := fields(n, "name type proxies url interval lazy tolerance")
		var g group
		if err != nil || n.Decode(&g) != nil || !cleanLabel(g.Name) || known[g.Name] || len(g.Members) == 0 || (g.Type != "select" && g.Type != "url-test") {
			return Inventory{}, ErrProfile
		}
		if g.Type == "url-test" {
			u, err := url.Parse(g.URL)
			if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || !PublicHost(u.Hostname()) {
				return Inventory{}, ErrProfile
			}
		}
		known[g.Name] = true
		groups[g.Name] = g
	}
	inv.Groups = len(groups)
	visited := make(map[string]bool)
	auto := make(map[string]bool)
	var visit func(string, int) bool
	visit = func(name string, depth int) bool {
		g, isGroup := groups[name]
		if !isGroup {
			return known[name]
		}
		if done, ok := visited[name]; ok {
			return done
		}
		if depth > 32 {
			return false
		}
		visited[name] = false
		for _, member := range g.Members {
			if !visit(member, depth+1) {
				return false
			}
			if g.Type == "url-test" {
				auto[member] = true
			}
		}
		visited[name] = true
		return true
	}
	for name := range groups {
		if !visit(name, 0) {
			return Inventory{}, ErrProfile
		}
	}
	targets := map[string]string{"DIRECT": Direct, "REJECT": Reject, "REJECT-DROP": Reject}
	for i := range inv.Servers {
		s := &inv.Servers[i]
		s.Eligible = auto[s.Name]
		if ids[s.ID] > 1 {
			inv.Collisions++
			if live != nil {
				delete(live.Nodes, s.ID)
			}
			s.ID = ""
			s.Exclusion = "Ambiguous server identity. Choose a unique entry."
			targets[s.Name] = Reject
		} else {
			targets[s.Name] = "server:" + s.ID
		}
	}
	if live != nil {
		// Keep the first choice of nested provider selectors, including
		// DIRECT and REJECT. Pingrunner owns the automatic pool, not the
		// provider's URL or an unfiltered fallback to the whole inventory.
		for name := range groups {
			next := name
			for targets[next] == "" {
				g := groups[next]
				if g.Type == "url-test" {
					targets[next] = Default
					break
				}
				next = g.Members[0]
			}
			targets[name] = targets[next]
		}
		live.Provider = make([]Rule, 0, len(root["rules"].Content))
	}
	for i, n := range root["rules"].Content {
		if n.Tag != "!!str" {
			return Inventory{}, ErrProfile
		}
		a := strings.Split(n.Value, ",")
		last := i == len(root["rules"].Content)-1
		if last != (a[0] == "MATCH") || last && (len(a) != 2 || !known[a[1]]) {
			return Inventory{}, ErrProfile
		}
		if !last {
			if len(a) < 3 || len(a) > 4 || !known[a[2]] || a[1] == "" {
				return Inventory{}, ErrProfile
			}
			if len(a) == 4 {
				if a[3] != "no-resolve" || a[0] != "IP-CIDR" && a[0] != "IP-CIDR6" && a[0] != "GEOIP" {
					return Inventory{}, ErrProfile
				}
				inv.NoResolve++
			}
			switch a[0] {
			case "IP-CIDR", "IP-CIDR6":
				prefix, err := netip.ParsePrefix(a[1])
				if err != nil || prefix.Addr().Is6() != (a[0] == "IP-CIDR6") {
					return Inventory{}, ErrProfile
				}
			case "GEOIP":
				inv.Geographic++
			case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD":
			default:
				return Inventory{}, ErrProfile
			}
		}
		if live != nil {
			r := Rule{Kind: "match", Via: targets[a[1]]}
			if !last {
				r.Via, r.Match, r.NoResolve = targets[a[2]], strings.ToLower(a[1]), len(a) == 4
				switch a[0] {
				case "DOMAIN":
					r.Kind = "domain"
				case "DOMAIN-SUFFIX":
					r.Kind = "suffix"
				case "DOMAIN-KEYWORD":
					r.Kind = "keyword"
				case "IP-CIDR", "IP-CIDR6":
					r.Kind = "cidr"
				case "GEOIP":
					if r.Match != "cn" {
						return Inventory{}, ErrProfile
					}
					r.Kind = "geoip"
				}
			}
			live.Provider = append(live.Provider, r)
		}
		inv.Rules++
	}
	return inv, nil
}
