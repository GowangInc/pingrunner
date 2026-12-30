package desktop

import (
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"

	"pingrunner/policy"
)

var profileFile = regexp.MustCompile(`^[A-Za-z0-9_-]+\.ya?ml$`)

type Source struct {
	Inventory   policy.Inventory
	Refreshable bool
}

// Discover only considers the selected local profile, never backups or other applications.
// The refresh credential is deliberately not included in the result.
func Discover(dir string) (Source, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Source{}, policy.ErrProfile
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
		return Source{}, policy.ErrProfile
	}
	defer index.Close()
	node, err := policy.Document(index)
	if err != nil {
		return Source{}, err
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
		return Source{}, policy.ErrProfile
	}
	var name string
	var refresh bool
	for _, item := range manifest.Items {
		if item.UID != manifest.Current {
			continue
		}
		if name != "" || !profileFile.MatchString(item.File) || item.Type != "remote" && item.Type != "local" {
			return Source{}, policy.ErrProfile
		}
		name = item.File
		u, err := url.Parse(item.Link)
		refresh = item.Type == "remote" && err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
	}
	if name == "" {
		return Source{}, policy.ErrProfile
	}
	f, err := read(filepath.Join("profiles", name))
	if err != nil {
		return Source{}, policy.ErrProfile
	}
	defer f.Close()
	inv, err := policy.Inspect(f)
	return Source{Inventory: inv, Refreshable: refresh}, err
}
