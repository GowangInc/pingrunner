package updates

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func mock(body string) *http.Client {
	return &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			return nil, fmt.Errorf("unexpected request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Header: make(http.Header)}, nil
	})}
}
func fixture(tag, platform, contents string) release {
	name, _ := assetName(platform)
	return release{Tag: tag, Assets: []asset{{Name: name, Size: int64(len(contents)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(contents))), URL: "https://github.com/" + repository + "/releases/download/" + tag + "/" + name}}}
}
func metadata(r release) *http.Client { b, _ := json.Marshal(r); return mock(string(b)) }
func TestCheckAndDownload(t *testing.T) {
	for _, platform := range []string{"android", "linux", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			r := fixture("v3.0.8", platform, "verified package")
			c := metadata(r)
			info, _, err := check(context.Background(), c, platform, "3.0.2")
			if err != nil || !info.Available || info.Tag != "v3.0.8" {
				t.Fatalf("check: %+v %v", info, err)
			}
			dir := t.TempDir()
			var received int64
			var verified bool
			notify := func(line string) {
				var event struct {
					Version  int
					Progress struct {
						Received, Total int64
						Verified        bool
					}
				}
				if json.Unmarshal([]byte(line), &event) != nil || event.Version != 1 {
					t.Fatal("invalid progress message")
				}
				p := event.Progress
				if p.Total != info.Size || p.Received < received || p.Received > info.Size || verified || p.Verified && received != info.Size {
					t.Fatal("incorrect transfer progress", line)
				}
				received, verified = p.Received, p.Verified
			}
			out, err := download(context.Background(), c, mock("verified package"), platform, "3.0.2", info.Tag, info.Digest, dir, notify)
			if !verified || received != info.Size {
				t.Fatal("missing verification after transfer")
			}
			if err != nil || VerifyFile(out.Path, info.Digest) != nil {
				t.Fatalf("download: %v", err)
			}
			old, _ := os.ReadFile(out.Path)
			received, verified = 0, false
			if _, err = download(context.Background(), c, mock("tampered package"), platform, "3.0.2", info.Tag, info.Digest, dir, notify); err == nil || verified || received != info.Size {
				t.Fatal("a full download with a bad hash must not signal verification")
			}
			now, _ := os.ReadFile(out.Path)
			if string(now) != string(old) {
				t.Fatal("existing package overwritten")
			}
			if _, err = download(context.Background(), c, mock("verified package"), platform, "3.0.2", "v3.0.7", info.Digest, dir, notify); err == nil {
				t.Fatal("accepted changed release")
			}
			if files, _ := os.ReadDir(dir); len(files) != 1 || filepath.Base(out.Path) != info.Name {
				t.Fatal("unexpected leftover")
			}
		})
	}
}
func TestSelection(t *testing.T) {
	cases := []struct {
		tag, current string
		available    bool
	}{
		{"v3.0.2", "3.0.2", false}, {"v2.9.9", "3.0.2", false}, {"v3.0.10", "3.0.9", true},
		{"v3.0.3-preview.1", "3.0.2", false}, {"v3.0.2", "3.0.2-preview.1", true},
	}
	for _, tc := range cases {
		i, _, e := check(context.Background(), metadata(fixture(tc.tag, "linux", "payload")), "linux", tc.current)
		if e != nil || i.Available != tc.available {
			t.Errorf("%+v: %+v %v", tc, i, e)
		}
	}
	for _, mutate := range []func(*release){
		func(r *release) { r.Draft = true }, func(r *release) { r.Prerelease = true },
		func(r *release) { r.Assets[0].URL = "https://example.invalid/file" },
		func(r *release) { r.Assets[0].Digest = "" }, func(r *release) { r.Assets[0].Size = maxAsset + 1 },
		func(r *release) { r.Assets = append(r.Assets, r.Assets[0]) },
	} {
		r := fixture("v3.0.5", "linux", "payload")
		mutate(&r)
		if _, _, err := check(context.Background(), metadata(r), "linux", "3.0.2"); err == nil {
			t.Fatal("accepted invalid release")
		}
	}
}
func TestRedirectPolicy(t *testing.T) {
	for _, s := range []string{"http://github.com/x", "https://github.com.example.invalid/x", "https://github.com:123/x", "https://someone" + "@" + "github.com/x", "https://example.invalid/x"} {
		u, _ := url.Parse(s)
		if trustedURL(u, true) {
			t.Fatal("accepted unsafe redirect")
		}
	}
	u, _ := url.Parse("https://release-assets.githubusercontent.com/github-production-release-asset")
	if !trustedURL(u, true) {
		t.Fatal("rejected GitHub asset redirect")
	}
}

func TestRateLimitedFallback(t *testing.T) {
	tag := "v3.0.8"
	name, _ := assetName("linux")
	contents := "verified package"
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(contents)))
	response := func(status int, body string, size int64, h http.Header) *http.Response {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), ContentLength: size, Header: h}
	}
	meta := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.github.com" {
			return response(403, "", 0, http.Header{"X-Ratelimit-Remaining": []string{"0"}}), nil
		}
		if r.Method != "HEAD" || r.URL.String() != "https://github.com/"+repository+"/releases/latest" {
			t.Fatal("unexpected redirect request")
		}
		return response(302, "", 0, http.Header{"Location": []string{"https://github.com/" + repository + "/releases/tag/" + tag}}), nil
	})}
	files := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/SHA256SUMS") {
			sum := strings.TrimPrefix(digest, "sha256:") + "  " + name + "\n"
			return response(200, sum, int64(len(sum)), http.Header{}), nil
		}
		if strings.HasSuffix(r.URL.Path, "/"+name) {
			if r.Method == "HEAD" {
				return response(200, "", int64(len(contents)), http.Header{}), nil
			}
			return response(200, contents, int64(len(contents)), http.Header{}), nil
		}
		t.Fatal("unexpected asset request")
		return nil, fmt.Errorf("unexpected")
	})}
	info, _, err := lookup(context.Background(), meta, files, "linux", "3.0.2")
	if err != nil || !info.Available || info.Digest != digest {
		t.Fatalf("fallback: %+v %v", info, err)
	}
	got, err := download(context.Background(), meta, files, "linux", "3.0.2", tag, digest, t.TempDir(), func(string) {})
	if err != nil || VerifyFile(got.Path, digest) != nil {
		t.Fatal("fallback download failed", err)
	}
}
