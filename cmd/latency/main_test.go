package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pingrunner/policy"
)

func TestFavoriteSelection(t *testing.T) {
	servers := []policy.Server{
		{ID: "11111111a", Region: "US"}, {ID: "22222222b", Region: "HK"}, {ID: "33333333c", Region: "JP"},
		{ID: "44444444d", Region: "HK", Exclusion: "2×"}, {ID: "55555555e", Region: "US", Exclusion: "ambiguous"},
	}
	selected, err := selectFavorites(servers, "US,HK", "-11111111,+33333333")
	if err != nil || len(selected) != 2 || selected[0].Region != "HK" || selected[1].Region != "JP" {
		t.Fatal("individual stars did not override regions")
	}
	for _, bad := range []string{"+44444444", "+55555555", "-11111111,+11111111", "+99999999"} {
		if _, err := selectFavorites(servers, "US", bad); err == nil {
			t.Fatal("accepted excluded or conflicting star")
		}
	}
	if _, err := selectFavorites(servers, "TW", ""); err == nil {
		t.Fatal("empty pool fell back to the subscription")
	}
}

func TestControllerRounds(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "profiles"), 0700); err != nil {
		t.Fatal(err)
	}
	write("profiles.yaml", "current: A\nitems: [{uid: A, type: local, file: demo.yaml}]")
	write("profiles/demo.yaml", `proxies:
  - {name: 'US A+B', type: trojan, server: a.example, port: 443, password: X}
  - {name: 'US B', type: trojan, server: b.example, port: 443, password: X}
  - {name: 'HK C', type: trojan, server: c.example, port: 443, password: X}
  - {name: 'HK D', type: trojan, server: d.example, port: 443, password: X}
  - {name: 'HK E', type: trojan, server: e.example, port: 443, password: X}
  - {name: 'US F', type: trojan, server: f.example, port: 443, password: X}
  - {name: 'HK 2x', type: trojan, server: g.example, port: 443, password: X}
  - {name: 'JP H', type: trojan, server: h.example, port: 443, password: X}
proxy-groups:
  - {name: Auto, type: url-test, proxies: ['US A+B','US B','HK C','HK D','HK E'], url: https://test.example/health}
rules: ['MATCH,Auto']`)
	socket := filepath.Join(dir, "local.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(socket, 0600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	calls, snapshots := 0, 0
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	values := map[string]int{"US A+B": 70, "US B": 90, "HK C": 35, "HK D": 15, "HK E": 10, "US F": 5}
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method != http.MethodGet {
			t.Error("unexpected write to controller")
		}
		switch r.URL.Path {
		case "/configs":
			if snapshots == 4 {
				cancel()
			}
			fmt.Fprint(w, `{"mixed-port":9363}`)
		case "/proxies":
			snapshots++
			proxies := map[string]any{}
			for name, ms := range values {
				stamp := time.Now()
				if name == "HK E" {
					stamp = stamp.Add(-time.Hour)
				}
				// A captive page can yield a fast delay but not the requested 204.
				alive := name != "HK D"
				h := map[string]any{"alive": alive, "history": []any{map[string]any{"delay": ms, "time": stamp}}}
				proxies[name] = map[string]any{"id": name, "name": name, "type": "Trojan", "extra": map[string]any{target: h}}
			}
			json.NewEncoder(w).Encode(map[string]any{"proxies": proxies})
			if snapshots == 2 {
				values["US B"] = 60
			}
		default:
			name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/proxies/"), "/delay")
			q := r.URL.Query()
			ms, ok := values[name]
			if !ok || r.URL.Path != "/proxies/"+name+"/delay" || q.Get("expected") != "204" || q.Get("url") != target || q.Get("timeout") != "5000" {
				t.Error("unexpected target, non-favorite or unbounded test")
			}
			calls++
			fmt.Fprintf(w, `{"delay":%d}`, ms)
		}
	})}
	go server.Serve(listener)
	defer server.Close()
	var buf bytes.Buffer
	if err := run(ctx, &buf, dir, socket, "US,HK", "", true, false, 0); err != nil || strings.Contains(buf.String(), "A+B") {
		t.Fatal("private names in offline listing or invalid profile")
	}
	buf.Reset()
	_ = run(ctx, &buf, dir, socket, "US,HK", "", false, true, time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	text := buf.String()
	if ctx.Err() != context.Canceled || snapshots != 4 || calls != 12 || strings.Count(text, "4/6 responded") != 2 || strings.Count(text, "HK FASTEST    35 ms") != 2 || !strings.Contains(text, `70 ms  "US A+B"`) || !strings.Contains(text, `US FASTEST    60 ms  "US B"`) || strings.Count(text, "manual only") != 2 || strings.Count(text, "failed") != 4 {
		t.Fatalf("wrong results, coverage or automatic refresh: %s", text)
	}
}
