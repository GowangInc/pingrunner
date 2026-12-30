package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectedProfile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "profiles"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	index := `current: A
items:
  - {uid: B, file: wrong.yaml, type: local}
  - {uid: A, file: sample.yaml, type: remote, url: 'https://example.org/sub'}
`
	write("profiles.yaml", index)
	write("profiles/sample.yaml", `proxies: [{name: US, type: anytls, server: test.example, port: 443, password: 'X'}]
proxy-groups: [{name: Pick, type: select, proxies: [US]}]
rules: ['MATCH,Pick']`)
	result, err := Discover(dir)
	if err != nil || !result.Refreshable || result.Inventory.Servers[0].Region != "US" {
		t.Fatal("did not discover selected link")
	}
	write("profiles.yaml", strings.Replace(index, "https:", "http:", 1))
	if result, err = Discover(dir); err != nil || result.Refreshable {
		t.Fatal("insecure URL accepted as renewable")
	}
	for _, file := range []string{"../profiles.yaml", "/tmp/file.yaml", "nested/bad.yaml", "link.yaml"} {
		if file == "link.yaml" {
			if err := os.Symlink("sample.yaml", filepath.Join(dir, "profiles", file)); err != nil {
				t.Fatal(err)
			}
		}
		write("profiles.yaml", strings.Replace(index, "sample.yaml", file, 1))
		if _, err := Discover(dir); err == nil {
			t.Fatal("unsafe local source")
		}
	}
}
