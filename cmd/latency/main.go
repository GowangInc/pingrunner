// Command latency asks an existing local Mihomo engine to test individual
// favorites. No selector changes, profile activation, TCP controller or proxy fallback.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"pingrunner/desktop"
	"pingrunner/policy"
)

// Use a fixed, distinct history key, not a test URL supplied by a profile.
const target = "https://www.gstatic.com/generate_204?pingrunner=latency"

var (
	errController = errors.New("Cannot read the selected owner-only Mihomo socket. Check the socket and running client.")
	errChanged    = errors.New("The profile or running server inventory changed or does not match. Check the selected client and start again.")
)

type proxy struct {
	ID, Type, Name string
	Extra          map[string]struct {
		Alive   bool
		History []struct {
			Time  time.Time
			Delay uint16
		}
	}
}

func controller(path string) *http.Transport {
	return &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
			return nil, errController
		}
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}
}

// RoundTrip never follows redirects. Controller errors, response bodies and
// request paths can contain private labels; never return them as diagnostics.
func get(ctx context.Context, tr *http.Transport, path string, out any) bool {
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost"+path, nil)
	if err != nil {
		return false
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, policy.MaxProfile+1))
	return err == nil && len(data) <= policy.MaxProfile && json.Unmarshal(data, out) == nil
}

func snapshot(ctx context.Context, tr *http.Transport, favorites []policy.Server) (map[string]proxy, error) {
	var reply struct{ Proxies map[string]proxy }
	if !get(ctx, tr, "/proxies", &reply) {
		return nil, errController
	}
	for _, s := range favorites {
		p := reply.Proxies[s.Name]
		if p.ID == "" || p.Name != s.Name || !strings.EqualFold(p.Type, s.Protocol) || s.Name == "." || s.Name == ".." {
			return nil, errChanged
		}
	}
	return reply.Proxies, nil
}

func measure(ctx context.Context, tr *http.Transport, favorites []policy.Server) error {
	before, err := snapshot(ctx, tr, favorites)
	if err != nil {
		return err
	}
	start := time.Now()
	var workers sync.WaitGroup
	for offset := range min(2, len(favorites)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := offset; i < len(favorites) && ctx.Err() == nil; i += 2 {
				s := &favorites[i]
				s.Delay = 0
				path := "/proxies/" + url.PathEscape(s.Name) + "/delay?timeout=5000&expected=204&url=" + url.QueryEscape(target)
				var result struct{ Delay uint16 }
				if get(ctx, tr, path, &result) && result.Delay <= 5000 {
					s.Delay = int(result.Delay)
				}
			}
		}()
	}
	workers.Wait()
	after, err := snapshot(ctx, tr, favorites)
	if err != nil {
		return err
	}
	for i, s := range favorites {
		p := after[s.Name]
		if p.ID != before[s.Name].ID {
			return errChanged
		}
		// Mihomo can return a positive delay for a wrong HTTP status. Only
		// the target-specific history records whether expected=204 matched.
		h := p.Extra[target]
		n := len(h.History)
		if !h.Alive || n == 0 || h.History[n-1].Time.Before(start) || int(h.History[n-1].Delay) != s.Delay {
			favorites[i].Delay = 0
		}
	}
	return nil
}

func selectFavorites(servers []policy.Server, regions, stars string) ([]policy.Server, error) {
	p := policy.Plan{Preferences: policy.Preferences{Regions: make(map[string]bool), Stars: make(map[string]bool)}}
	if regions != "" {
		for _, code := range strings.Split(strings.ToUpper(regions), ",") {
			if code == "" || policy.RegionHint(code) != code {
				return nil, errors.New("Choose comma-separated region codes: US, HK, JP, SG, GB, TW or KR.")
			}
			p.Regions[code] = true
		}
	}
	if stars != "" {
		for _, item := range strings.Split(stars, ",") {
			var id string
			if len(item) == 9 && (item[0] == '+' || item[0] == '-') {
				for _, s := range servers {
					if strings.HasPrefix(s.ID, item[1:]) {
						if id != "" || s.Exclusion != "" {
							return nil, errChanged
						}
						id = s.ID
					}
				}
			}
			if _, duplicate := p.Stars[id]; id == "" || duplicate {
				return nil, errors.New("Use unique +ID or -ID entries from --list, separated by commas.")
			}
			p.Stars[id] = item[0] == '+'
		}
	}
	var favorites []policy.Server
	for _, s := range servers {
		if p.Favorite(s) {
			favorites = append(favorites, s)
		}
	}
	if len(favorites) == 0 {
		return nil, errors.New("No favorites in this selection. Use --list to choose a region or individual servers.")
	}
	return favorites, nil
}

func label(s policy.Server, names bool) string {
	if names {
		return fmt.Sprintf("%q", s.Name)
	}
	return fmt.Sprintf("%.8s", s.ID)
}

func report(w io.Writer, favorites []policy.Server, names bool) int {
	slices.SortStableFunc(favorites, func(a, b policy.Server) int {
		if (a.Delay == 0) != (b.Delay == 0) {
			return b.Delay - a.Delay
		}
		return a.Delay - b.Delay
	})
	leaders := make(map[string]string)
	passed := 0
	for _, s := range favorites {
		if s.Delay == 0 {
			continue
		}
		passed++
		if s.Region != "" && s.Eligible && leaders[s.Region] == "" {
			leaders[s.Region] = s.ID
			fmt.Fprintf(w, "%s FASTEST  %4d ms  %s  %s×\n", s.Region, s.Delay, label(s, names), s.Rate)
		}
	}
	for _, s := range favorites {
		if leaders[s.Region] == s.ID {
			continue
		}
		measurement := " failed"
		if s.Delay > 0 {
			measurement = fmt.Sprintf("%4d ms", s.Delay)
		}
		note := ""
		if !s.Eligible {
			note = "  manual only"
		}
		fmt.Fprintf(w, "%-2s          %s  %s  %s×%s\n", s.Region, measurement, label(s, names), s.Rate, note)
	}
	fmt.Fprintf(w, "%d/%d responded · latency only, not server identity verification\n", passed, len(favorites))
	return passed
}

func run(ctx context.Context, out io.Writer, dir, socket, regions, stars string, list, names bool, period time.Duration) error {
	source, err := desktop.Discover(dir)
	if err != nil {
		return err
	}
	servers := source.Inventory.Servers
	if list {
		for _, s := range servers {
			if s.Exclusion == "" {
				fmt.Fprintf(out, "%.8s  %-2s  %s×  %s", s.ID, s.Region, s.Rate, s.Protocol)
				if names {
					fmt.Fprint(out, "  ", label(s, true))
				}
				fmt.Fprintln(out)
			}
		}
		return nil
	}
	if !filepath.IsAbs(socket) {
		return errController
	}
	lock, err := os.Open(dir)
	if err != nil {
		return policy.ErrProfile
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("Cannot lock the local profile directory for testing. Check for another running tester.")
	}
	tr := controller(socket)
	defer tr.CloseIdleConnections()
	selection, err := selectFavorites(servers, regions, stars)
	if err != nil {
		return err
	}
	favorites := make([]policy.Server, len(selection))
	interval := period
	for {
		copy(favorites, selection)
		var cfg struct {
			Port uint16 `json:"mixed-port"`
		}
		if !get(ctx, tr, "/configs", &cfg) || cfg.Port == 0 {
			return errController
		}
		fmt.Fprintf(out, "\n%s · Mihomo port %d · testing %d favorites via HTTPS\n", time.Now().Format("15:04:05"), cfg.Port, len(favorites))
		if err := measure(ctx, tr, favorites); err != nil {
			return err
		}
		if !unchanged(dir, servers) {
			return errChanged
		}
		passed := report(out, favorites, names)
		if period == 0 {
			if passed == 0 {
				return errors.New("No favorite returned the expected response.")
			}
			return nil
		}
		if passed == 0 {
			interval = min(interval*2, 4*period)
		} else {
			interval = period
		}
		wait := interval + rand.N(period/10)
		fmt.Fprintf(out, "Auto on · next check in %s · Ctrl+C to stop\n", wait.Round(time.Second))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		if !unchanged(dir, servers) {
			return errChanged
		}
	}
}

func unchanged(dir string, servers []policy.Server) bool {
	fresh, err := desktop.Discover(dir)
	return err == nil && slices.Equal(servers, fresh.Inventory.Servers)
}

func main() {
	live := flag.Bool("run", false, "send HTTPS latency probes through the running Mihomo client")
	list := flag.Bool("list", false, "list available server IDs offline")
	watch := flag.Bool("watch", false, "with --run, repeat about every five minutes until Ctrl+C")
	names := flag.Bool("names", false, "include private server labels in local output")
	regions := flag.String("regions", "US,HK", "comma-separated Favorite regions")
	stars := flag.String("stars", "", "comma-separated +ID and -ID overrides from --list")
	dir := flag.String("dir", "", "Clash Verge data directory (default: platform location)")
	socket := flag.String("socket", "", "owner-only Mihomo Unix socket (default: Linux Verge service)")
	flag.Parse()
	if *live == *list || *watch && !*live || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if *dir == "" {
		var err error
		*dir, err = desktop.VergeDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if *socket == "" {
		*socket = fmt.Sprintf("/run/clash-verge-service/users/%d/verge-mihomo.sock", os.Getuid())
	}
	var period time.Duration
	if *watch {
		period = 5 * time.Minute
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Stdout, *dir, *socket, *regions, *stars, *list, *names, period); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
