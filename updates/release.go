// Package updates retrieves public Pingrunner releases without accessing profiles.
package updates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const Version = "3.0.6"
const repository = "GowangInc/pingrunner"
const api = "https://api.github.com/repos/" + repository + "/releases/latest"
const maxAsset = 256 << 20
const maxMetadata = 1 << 20

var versionPattern = regexp.MustCompile(`^v?(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)
var errRateLimited = errors.New("GitHub API rate limit reached.")
var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

type release struct {
	Tag        string  `json:"tag_name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []asset `json:"assets"`
}
type asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}
type Info struct {
	Current   string `json:"current"`
	Tag       string `json:"tag,omitempty"`
	Name      string `json:"name,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Available bool   `json:"available"`
	Digest    string `json:"digest,omitempty"`
}
type Downloaded struct {
	Info
	Path string `json:"path"`
}

func compare(a, b string) (int, error) {
	x, y := versionPattern.FindStringSubmatch(a), versionPattern.FindStringSubmatch(b)
	if x == nil || y == nil {
		return 0, errors.New("Unrecognized release version.")
	}
	for i := 1; i <= 3; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m < n {
			return -1, nil
		}
		if m > n {
			return 1, nil
		}
	}
	if x[4] == y[4] {
		return 0, nil
	}
	if x[4] == "" {
		return 1, nil
	}
	if y[4] == "" {
		return -1, nil
	}
	aa, bb := strings.Split(x[4], "."), strings.Split(y[4], ".")
	for i := 0; i < len(aa) && i < len(bb); i++ {
		if aa[i] == bb[i] {
			continue
		}
		m, me := strconv.ParseUint(aa[i], 10, 64)
		n, ne := strconv.ParseUint(bb[i], 10, 64)
		if me == nil && ne == nil {
			if m < n {
				return -1, nil
			}
			if m > n {
				return 1, nil
			}
			return 0, errors.New("Invalid release version.")
		}
		if me == nil {
			return -1, nil
		}
		if ne == nil {
			return 1, nil
		}
		if aa[i] < bb[i] {
			return -1, nil
		}
		return 1, nil
	}
	if len(aa) < len(bb) {
		return -1, nil
	}
	return 1, nil
}

func assetName(platform string) (string, error) {
	switch platform {
	case "android":
		return "Pingrunner-Android-v3.apk", nil
	case "linux":
		return "Pingrunner-Linux-v3.zip", nil
	case "darwin":
		return "Pingrunner-macOS-v3.zip", nil
	}
	return "", errors.New("No release package for this platform.")
}

func trustedURL(u *url.URL, assetRedirect bool) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" {
		return false
	}
	if !assetRedirect {
		return u.Host == "api.github.com"
	}
	switch u.Host {
	case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return true
	}
	return false
}

func client(redirect bool) *http.Client {
	return &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !redirect || len(via) >= 5 || !trustedURL(req.URL, true) {
			return errors.New("Unsafe release redirect.")
		}
		return nil
	}}
}

func get(ctx context.Context, c *http.Client, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Pingrunner-updater/"+Version)
	if req.URL.Host == "api.github.com" {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	r, err := c.Do(req)
	if err != nil {
		return nil, errors.New("Could not reach GitHub. Check your connection and retry.")
	}
	if r.StatusCode != http.StatusOK {
		r.Body.Close()
		if req.URL.Host == "api.github.com" && (r.StatusCode == http.StatusTooManyRequests || (r.StatusCode == http.StatusForbidden && r.Header.Get("X-RateLimit-Remaining") == "0")) {
			return nil, errRateLimited
		}
		return nil, errors.New("GitHub release unavailable. Try again later.")
	}
	return r, nil
}

func check(ctx context.Context, c *http.Client, platform, current string) (Info, asset, error) {
	info := Info{Current: current}
	name, err := assetName(platform)
	if err != nil {
		return info, asset{}, err
	}
	r, err := get(ctx, c, api)
	if err != nil {
		return info, asset{}, err
	}
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxMetadata+1))
	if err != nil || len(raw) > maxMetadata {
		return info, asset{}, errors.New("Invalid release metadata.")
	}
	var rel release
	if json.Unmarshal(raw, &rel) != nil || rel.Draft || rel.Prerelease {
		return info, asset{}, errors.New("No stable release available.")
	}
	cmp, err := compare(rel.Tag, current)
	if err != nil {
		return info, asset{}, err
	}
	// GitHub can mark a preview as latest without its pre-release flag.
	if versionPattern.FindStringSubmatch(rel.Tag)[4] != "" && !strings.Contains(current, "-") {
		return info, asset{}, nil
	}
	if cmp <= 0 {
		return info, asset{}, nil
	}
	var a asset
	count := 0
	for _, v := range rel.Assets {
		if v.Name == name {
			a = v
			count++
		}
	}
	expected := "https://github.com/" + repository + "/releases/download/" + rel.Tag + "/" + name
	if count != 1 || a.URL != expected || a.Size <= 0 || a.Size > maxAsset || !digestPattern.MatchString(a.Digest) {
		return info, asset{}, errors.New("Release package or its verified SHA-256 digest is missing.")
	}
	info.Tag, info.Name, info.Size, info.Digest, info.Available = rel.Tag, name, a.Size, a.Digest, true
	return info, a, nil
}

// A shared public IP can exhaust GitHub's anonymous REST limit. The same
// repository's latest-release redirect and immutable named checksum asset
// provide a no-credentials fallback. Never accept a checksum from another host.
func lookup(ctx context.Context, metadata, assets *http.Client, platform, current string) (Info, asset, error) {
	info, a, err := check(ctx, metadata, platform, current)
	if !errors.Is(err, errRateLimited) {
		return info, a, err
	}
	return fallback(ctx, metadata, assets, platform, current)
}

func fallback(ctx context.Context, metadata, assets *http.Client, platform, current string) (Info, asset, error) {
	info := Info{Current: current}
	name, err := assetName(platform)
	if err != nil {
		return info, asset{}, err
	}
	nofollow := *metadata
	nofollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	prefix := "https://github.com/" + repository + "/releases/"
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, prefix+"latest", nil)
	if err != nil {
		return info, asset{}, err
	}
	r, err := nofollow.Do(req)
	if err != nil {
		return info, asset{}, errRateLimited
	}
	r.Body.Close()
	if r.StatusCode != 302 && r.StatusCode != 301 && r.StatusCode != 307 {
		return info, asset{}, errRateLimited
	}
	location := r.Header.Get("Location")
	if !strings.HasPrefix(location, prefix+"tag/") {
		return info, asset{}, errors.New("Invalid latest-release link.")
	}
	tag := strings.TrimPrefix(location, prefix+"tag/")
	cmp, err := compare(tag, current)
	if err != nil {
		return info, asset{}, err
	}
	if cmp <= 0 || (versionPattern.FindStringSubmatch(tag)[4] != "" && !strings.Contains(current, "-")) {
		return info, asset{}, nil
	}
	base := prefix + "download/" + tag + "/"
	sum, err := get(ctx, assets, base+"SHA256SUMS")
	if err != nil {
		return info, asset{}, err
	}
	defer sum.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(sum.Body, 65537))
	if err != nil || len(raw) > 65536 {
		return info, asset{}, errors.New("Invalid release checksum file.")
	}
	digest := ""
	count := 0
	for _, line := range strings.Split(string(raw), "\n") {
		parts := strings.Fields(line)
		if len(parts) == 2 && parts[1] == name {
			digest = "sha256:" + strings.ToLower(parts[0])
			count++
		}
	}
	if count != 1 || !digestPattern.MatchString(digest) {
		return info, asset{}, errors.New("Missing verified release checksum.")
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodHead, base+name, nil)
	if err != nil {
		return info, asset{}, err
	}
	r, err = assets.Do(req)
	if err != nil {
		return info, asset{}, errors.New("Release package unavailable.")
	}
	r.Body.Close()
	if r.StatusCode != http.StatusOK || r.ContentLength <= 0 || r.ContentLength > maxAsset {
		return info, asset{}, errors.New("Invalid release package size.")
	}
	a := asset{Name: name, URL: base + name, Size: r.ContentLength, Digest: digest}
	return Info{Current: current, Tag: tag, Name: name, Size: a.Size, Digest: digest, Available: true}, a, nil
}

func Check(platform, current string) (Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info, _, err := lookup(ctx, client(false), client(true), platform, current)
	return info, err
}

// Progress is a nonterminal bridge message. Only the final result may carry a path.
type transfer struct {
	received, total int64
	last            time.Time
	notify          func(string)
}

func (t *transfer) report(verified bool) {
	t.notify(fmt.Sprintf(`{"version":1,"progress":{"received":%d,"total":%d,"verified":%t}}`, t.received, t.total, verified))
}

func (t *transfer) Write(p []byte) (int, error) {
	t.received += int64(len(p))
	if t.received <= t.total && (t.received == t.total || time.Since(t.last) >= 250*time.Millisecond) {
		t.last = time.Now()
		t.report(false)
	}
	return len(p), nil
}

func download(ctx context.Context, metadata, assets *http.Client, platform, current, tag, digest, dir string, notify func(string)) (Downloaded, error) {
	info, a, err := lookup(ctx, metadata, assets, platform, current)
	fail := Downloaded{}
	if err != nil {
		return fail, err
	}
	if !info.Available || info.Tag != tag || info.Digest != digest {
		return fail, errors.New("The release changed. Check for updates again.")
	}
	if !filepath.IsAbs(dir) {
		return fail, errors.New("Invalid download directory.")
	}
	r, err := get(ctx, assets, a.URL)
	if err != nil {
		return fail, err
	}
	defer r.Body.Close()
	if r.ContentLength >= 0 && r.ContentLength != a.Size {
		return fail, errors.New("Download size does not match the release.")
	}
	f, err := os.CreateTemp(dir, "pingrunner-update-*.part")
	if err != nil {
		return fail, errors.New("Could not create update file.")
	}
	path := f.Name()
	defer os.Remove(path)
	defer f.Close()
	h := sha256.New()
	progress := &transfer{total: a.Size, notify: notify}
	progress.report(false)
	n, err := io.Copy(io.MultiWriter(f, h, progress), io.LimitReader(r.Body, a.Size+1))
	if err != nil || n < a.Size {
		return fail, errors.New("The download stopped early. Check your connection and free space, then retry.")
	}
	if n != a.Size || "sha256:"+hex.EncodeToString(h.Sum(nil)) != a.Digest {
		return fail, errors.New("Update integrity check failed. No changes were made.")
	}
	if f.Sync() != nil || f.Close() != nil {
		return fail, errors.New("Could not save the verified update.")
	}
	final := filepath.Join(dir, a.Name)
	if err = os.Rename(path, final); err != nil {
		return fail, errors.New("Could not save the verified update.")
	}
	progress.report(true)
	return Downloaded{Info: info, Path: final}, nil
}

func Download(platform, current, tag, digest, dir string, notify func(string)) (Downloaded, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return download(ctx, client(false), client(true), platform, current, tag, digest, dir, notify)
}

func VerifyFile(path, digest string) error {
	if !digestPattern.MatchString(digest) {
		return errors.New("Invalid digest.")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxAsset {
		return errors.New("Invalid update file.")
	}
	h := sha256.New()
	if _, err = io.Copy(h, io.LimitReader(f, maxAsset+1)); err != nil {
		return err
	}
	if fmt.Sprintf("sha256:%x", h.Sum(nil)) != digest {
		return errors.New("Update integrity check failed.")
	}
	return nil
}
