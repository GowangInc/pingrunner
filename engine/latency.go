//go:build pingrunner

package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	M "github.com/sagernet/sing/common/metadata"

	"pingrunner/policy"
)

const healthURL = "https://www.gstatic.com/generate_204?pingrunner=latency"

// Both TLS layers must complete: authenticating a relay alone says nothing
// about whether it can carry traffic to the test destination.
func measure(ctx context.Context, nodes *pool, id, target string, trust *tls.Config) int {
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		return 0
	}
	transport := &http.Transport{TLSClientConfig: trust, DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10, DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
		return nodes.dial(ctx, id, "tcp", M.ParseSocksaddr(address))
	}}
	defer transport.CloseIdleConnections()
	start := time.Now()
	resp, err := transport.RoundTrip(request)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return 0
	}
	return max(1, int(time.Since(start).Milliseconds()))
}

func (c *Client) cancelTest() {
	if c.testCancel != nil {
		c.testCancel()
		c.testCancel = nil
		c.round++
	}
	c.finished, c.total = 0, 0
}

// One latency round covers all Favorites, a single pinned server, or a saved region's Favorites.
func testTargets(plan policy.Plan, only string) []int {
	var indices []int
	for i, s := range plan.Servers {
		if !s.Verified {
			continue
		}
		if only == "" && plan.Favorite(s) || only == s.ID {
			indices = append(indices, i)
			continue
		}
		if region, ok := strings.CutPrefix(only, "region:"); ok && region != "" && plan.Favorite(s) && s.Region == region {
			indices = append(indices, i)
		}
	}
	return indices
}
func (c *Client) beginTest(only string) error {
	if c.testCancel != nil {
		return errors.New("A latency test is already running.")
	}
	if c.expired() {
		return errors.New("Refresh the expired subscription first.")
	}
	plan := c.session.Active
	indices := testTargets(plan, only)
	if len(indices) == 0 {
		if region, ok := strings.CutPrefix(only, "region:"); ok && region != "" {
			return errors.New("No favorites in " + region + " yet.")
		}
		return errors.New("Choose a Favorite or an available server first.")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.round++
	c.testCancel = cancel
	c.finished, c.total = 0, len(indices)
	go c.runTest(ctx, c.round, c.pool, indices, func(ctx context.Context, n *pool, id string) int { return measure(ctx, n, id, healthURL, nil) })
	return nil
}

func (c *Client) runTest(ctx context.Context, round uint64, nodes *pool, indices []int, probe func(context.Context, *pool, string) int) {
	c.mu.Lock()
	if c.round != round {
		c.mu.Unlock()
		return
	}
	servers := slices.Clone(c.session.Active.Servers)
	c.mu.Unlock()
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(2, len(indices)) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				s := &servers[i]
				s.Delay = probe(ctx, nodes, s.ID)
				s.Online = s.Delay > 0
				c.mu.Lock()
				if c.round == round {
					c.finished++
				}
				c.mu.Unlock()
			}
		})
	}
feed:
	for _, i := range indices {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.round != round || ctx.Err() != nil {
		return
	}
	c.testCancel()
	c.testCancel = nil
	c.lastTest = time.Now().Unix()
	c.failures = min(c.failures+1, 3)
	for _, i := range indices {
		if servers[i].Online {
			c.failures = 0
			break
		}
	}
	c.nextTest = time.Now().Add((5 * time.Minute << c.failures) + rand.N(30*time.Second))
	c.session.Update(servers, c.session.Active.Network)
}
