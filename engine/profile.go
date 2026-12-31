//go:build pingrunner

package engine

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"pingrunner/desktop"
	"pingrunner/policy"
)

var errDownload = errors.New("Cannot download this subscription. Check the HTTPS link and network. The previous profile is unchanged.")

type snapshot struct {
	Version int                `json:"version"`
	Profile []byte             `json:"profile"`
	Link    string             `json:"link,omitempty"`
	Expires int64              `json:"expires,omitempty"`
	Prefs   policy.Preferences `json:"preferences"`
	Classic bool               `json:"classic,omitempty"`
}

func validLink(link string) bool {
	u, err := url.Parse(link)
	return err == nil && len(link) <= 4096 && u.Scheme == "https" && u.User == nil && u.Fragment == "" && policy.PublicHost(u.Hostname()) && !strings.ContainsAny(link, " \r\n\t")
}

func readProfile(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, policy.MaxProfile+1))
	if err != nil || len(b) == 0 || len(b) > policy.MaxProfile {
		return nil, policy.ErrProfile
	}
	return b, nil
}

func fetch(ctx context.Context, link string, tr *http.Transport) (snapshot, error) {
	if !validLink(link) {
		return snapshot{}, errDownload
	}
	client := http.Client{Timeout: 18 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return snapshot{}, errDownload
	}
	req.Header.Set("User-Agent", "Clash.Meta/Pingrunner")
	resp, err := client.Do(req)
	if err != nil {
		return snapshot{}, errDownload
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > policy.MaxProfile {
		return snapshot{}, errDownload
	}
	s := snapshot{Link: link}
	for _, part := range strings.Split(resp.Header.Get("Subscription-Userinfo"), ";") {
		key, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.EqualFold(strings.TrimSpace(key), "expire") {
			s.Expires, err = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil || s.Expires < 0 {
				return snapshot{}, errDownload
			}
		}
	}
	s.Profile, err = readProfile(resp.Body)
	return s, err
}

func (c *Client) unlock(text string) error {
	key, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(key) != 32 || c.mobile || c.vault != nil || c.profile != nil {
		return errDenied
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return errDenied
	}
	c.vault, err = cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return errDenied
	}
	return nil
}

var domain = []byte("org.pingrunner.snapshot.v1")

func (c *Client) save() string {
	if !c.mobile && c.vault == nil {
		return ""
	}
	s := c.saved
	s.Prefs = c.session.Active.Preferences
	plain, _ := json.Marshal(s)
	defer clear(plain)
	data := plain
	if !c.mobile {
		data = c.vault.Seal(nil, nil, plain, domain)
	}
	// Android's host encrypts the native-only field with Android Keystore.
	return base64.StdEncoding.EncodeToString(data)
}

func (c *Client) load(op, text string) (snapshot, error) {
	var s snapshot
	var err error
	switch op {
	case "file":
		s.Profile, err = base64.StdEncoding.DecodeString(text)
	case "verge":
		if c.mobile {
			return s, errDenied
		}
		var dir string
		dir, err = desktop.VergeDir()
		if err == nil {
			err = desktop.WithSelected(dir, func(f io.Reader, link string) error {
				if validLink(link) {
					s.Link = link
				}
				s.Profile, err = readProfile(f)
				return err
			})
		}
	case "refresh", "link":
		if op == "refresh" {
			text = c.saved.Link
		}
		return fetch(context.Background(), text, &http.Transport{DialContext: dialer(c.protect, true).DialContext, MaxResponseHeaderBytes: 64 << 10})
	case "restore":
		if c.profile != nil || !c.mobile && c.vault == nil {
			return s, errDenied
		}
		var raw []byte
		raw, err = base64.StdEncoding.DecodeString(text)
		if err == nil && !c.mobile {
			raw, err = c.vault.Open(nil, nil, raw, domain)
		}
		defer clear(raw)
		if err != nil || json.Unmarshal(raw, &s) != nil || s.Version != 1 || s.Link != "" && !validLink(s.Link) {
			return snapshot{}, policy.ErrProfile
		}
	default:
		return s, errDenied
	}
	if err != nil {
		return snapshot{}, policy.ErrProfile
	}
	return s, nil
}

func (c *Client) install(s snapshot, op string) error {
	p, err := policy.OpenProfile(bytes.NewReader(s.Profile))
	if err != nil {
		return err
	}
	prefs := policy.Preferences{Enabled: true, Mode: policy.Global, Coverage: "proxy", Regions: map[string]bool{"US": true, "HK": true}, Stars: map[string]bool{}}
	if c.mobile {
		prefs.Coverage = "android"
	}
	if op == "restore" {
		if s.Prefs.Regions == nil || s.Prefs.Stars == nil || s.Prefs.Coverage != prefs.Coverage || !s.Prefs.Enabled ||
			(s.Prefs.Mode != policy.Selective && s.Prefs.Mode != policy.Smart && s.Prefs.Mode != policy.Global) ||
			len(s.Prefs.Rules) > 128 || (policy.Plan{}).ValidateRules(s.Prefs.Rules) != nil {
			return policy.ErrProfile
		}
		prefs = s.Prefs
	}
	nodes, err := makePool(p.Nodes, c.protect)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.pool
	if op == "refresh" {
		prefs = c.session.Active.Preferences
	}
	plan := policy.Plan{Preferences: prefs, Servers: p.Servers, Provider: p.Provider, Network: c.session.Active.Network}
	for i := range plan.Servers {
		v := &plan.Servers[i]
		// Verified denotes enforced server authentication, not reachability.
		// A saved default may connect before any optional latency tests.
		v.Verified = v.ID != ""
		v.Online = v.Verified
		if op == "refresh" {
			if prior, ok := c.session.Active.Server(v.ID); ok && prior.ID != "" && c.profile.Nodes[v.ID].Credential == p.Nodes[v.ID].Credential {
				v.Delay, v.Online = prior.Delay, prior.Online
			}
		}
	}
	if op != "restore" && op != "refresh" {
		for _, v := range plan.Servers {
			if plan.Favorite(v) && v.Verified {
				plan.Selection = "fav:" + v.ID
				break
			}
		}
		// Never silently opt into a doubled or conflicting price.
		if plan.Selection == "" {
			for _, v := range plan.Servers {
				if v.Exclusion == "" && v.Verified {
					plan.Selection = "server:" + v.ID
					break
				}
			}
		}
		c.events = nil
		c.auto = false
		c.lastTest = 0
	}
	c.cancelTest()
	c.failures = 0
	c.nextTest = time.Time{}
	s.Version = 1
	if op != "restore" {
		s.Classic = c.saved.Classic
	}
	c.saved, c.profile, c.pool = s, &p, nodes
	c.session = policy.Session{Active: plan, Generation: c.session.Generation + 1}
	if old != nil {
		old.release(true)
	}
	return nil
}
