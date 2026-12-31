//go:build linux || darwin

package updates

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func testZip(t *testing.T, extra string, omit bool) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "update.zip")
	f, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name := range linuxFiles {
		if omit && name == "pingrunner-core" {
			continue
		}
		w, err := z.Create("Pingrunner-Linux-v3/" + name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("fixture"))
	}
	if extra != "" {
		w, err := z.Create(extra)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("extra"))
	}
	if z.Close() != nil || f.Close() != nil {
		t.Fatal("zip close")
	}
	return filename
}
func TestExtract(t *testing.T) {
	stage := t.TempDir()
	if err := extract(testZip(t, "", false), stage, "linux"); err != nil {
		t.Fatal(err)
	}
	for name := range linuxFiles {
		if _, err := os.Stat(filepath.Join(stage, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := validateTarget(stage, "linux"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "private-profile.json"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateTarget(stage, "linux"); err == nil {
		t.Fatal("allowed unrelated data in install target")
	}
}
func TestUnsafeZip(t *testing.T) {
	for _, extra := range []string{"../escape", "Pingrunner-Linux-v3/../../escape", "Pingrunner-Linux-v3/extra", "Pingrunner-Linux-v3/pingrunner", "/absolute"} {
		if err := extract(testZip(t, extra, false), t.TempDir(), "linux"); err == nil {
			t.Fatal("accepted unsafe archive", extra)
		}
	}
	if err := extract(testZip(t, "", true), t.TempDir(), "linux"); err == nil {
		t.Fatal("accepted incomplete archive")
	}
}
