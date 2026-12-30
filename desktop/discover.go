package desktop

import (
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"

	"pingrunner/policy"
)

var profileFile = regexp.MustCompile(`^[A-Za-z0-9_-]+\.ya?ml$`)

type Source struct {
	Inventory   policy.Inventory
	Refreshable bool
}

// VergeDir returns the platform's data directory without reading any profiles.
func VergeDir() (string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" || runtime.GOOS == "darwin" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", policy.ErrProfile
		}
		data = filepath.Join(home, ".local", "share")
		if runtime.GOOS == "darwin" {
			data = filepath.Join(home, "Library", "Application Support")
		}
	}
	return filepath.Join(data, "io.github.clash-verge-rev.clash-verge-rev"), nil
}

// Discover only considers the selected local profile, never backups or other applications.
// The refresh credential is deliberately not included in the result.
func Discover(dir string) (Source, error) {
	var result Source
	err := WithSelected(dir, func(f io.Reader, link string) error {
		inv, err := policy.Inspect(f)
		result = Source{Inventory: inv, Refreshable: link != ""}
		return err
	})
	return result, err
}

// WithSelected is the native import boundary. Only the selected regular
// file and its HTTPS refresh link may be consumed by the caller.
func WithSelected(dir string, consume func(io.Reader, string) error) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return policy.ErrProfile
	}
	defer root.Close()
	read := func(name string) (io.ReadCloser, error) {
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() > policy.MaxProfile {
			return nil, policy.ErrProfile
		}
		return root.Open(name)
	}
	index, err := read("profiles.yaml")
	if err != nil {
		return policy.ErrProfile
	}
	defer index.Close()
	node, err := policy.Document(index)
	if err != nil {
		return err
	}
	var manifest struct {
		Current string `yaml:"current"`
		Items   []struct {
			UID  string `yaml:"uid"`
			Type string `yaml:"type"`
			File string `yaml:"file"`
			Link string `yaml:"url"`
		} `yaml:"items"`
	}
	if node.Decode(&manifest) != nil || manifest.Current == "" {
		return policy.ErrProfile
	}
	var name string
	var link string
	for _, item := range manifest.Items {
		if item.UID != manifest.Current {
			continue
		}
		if name != "" || !profileFile.MatchString(item.File) || item.Type != "remote" && item.Type != "local" {
			return policy.ErrProfile
		}
		name = item.File
		u, err := url.Parse(item.Link)
		if item.Type == "remote" && err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil {
			link = item.Link
		}
	}
	if name == "" {
		return policy.ErrProfile
	}
	f, err := read(filepath.Join("profiles", name))
	if err != nil {
		return policy.ErrProfile
	}
	defer f.Close()
	return consume(f, link)
}
