//go:build linux || darwin

package updates

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

var linuxFiles = map[string]bool{"pingrunner": true, "pingrunner-core": true, "Pingrunner.html": true, "icon.png": true, "LICENSE": true, "THIRD_PARTY_NOTICES.md": true}
var macFiles = map[string]bool{"Contents/Info.plist": true, "Contents/MacOS/Pingrunner": true, "Contents/MacOS/pingrunner-core": true, "Contents/Resources/Pingrunner.html": true, "Contents/Resources/Runner.icns": true, "Contents/Resources/LICENSE": true, "Contents/Resources/THIRD_PARTY_NOTICES.md": true, "Contents/_CodeSignature/CodeResources": true}

func layout(platform string) (string, map[string]bool, error) {
	if platform == "linux" {
		return "Pingrunner-Linux-v3", linuxFiles, nil
	}
	if platform == "darwin" {
		return "Pingrunner.app", macFiles, nil
	}
	return "", nil, errors.New("Unsupported desktop platform.")
}
func validName(name string, allowed map[string]bool) bool {
	if allowed[name] {
		return true
	}
	for member := range allowed {
		if strings.HasPrefix(member, name+"/") {
			return true
		}
	}
	return false
}

func extract(archive, stage, platform string) error {
	root, allowed, err := layout(platform)
	if err != nil {
		return err
	}
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	if len(z.File) > 64 {
		return errors.New("Unexpected update layout.")
	}
	seen := map[string]bool{}
	var total uint64
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if path.Clean(name) != name || strings.Contains(name, "\\") || strings.Contains(name, "\x00") || path.IsAbs(name) || name == "." || strings.HasPrefix(name, "../") {
			return errors.New("Unsafe update archive.")
		}
		if name == root && f.FileInfo().IsDir() {
			continue
		}
		prefix := root + "/"
		if !strings.HasPrefix(name, prefix) {
			return errors.New("Unexpected update archive layout.")
		}
		rel := strings.TrimPrefix(name, prefix)
		if !validName(rel, allowed) || seen[rel] {
			return errors.New("Unexpected or repeated update member.")
		}
		seen[rel] = true
		target := filepath.Join(stage, filepath.FromSlash(rel))
		if f.FileInfo().IsDir() {
			if allowed[rel] {
				return errors.New("Expected update file, got directory.")
			}
			if err = os.MkdirAll(target, 0755); err != nil {
				return err
			}
			continue
		}
		if !allowed[rel] || !f.Mode().IsRegular() || f.UncompressedSize64 > maxAsset || total+f.UncompressedSize64 > maxAsset*2 {
			return errors.New("Invalid update member.")
		}
		total += f.UncompressedSize64
		if err = os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		mode := os.FileMode(0644)
		if rel == "pingrunner" || rel == "pingrunner-core" || strings.HasPrefix(rel, "Contents/MacOS/") {
			mode = 0755
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			in.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
		inErr := in.Close()
		outErr := out.Close()
		if copyErr != nil || inErr != nil || outErr != nil || n != int64(f.UncompressedSize64) {
			return errors.New("Incomplete update member.")
		}
	}
	for rel := range allowed {
		info, err := os.Lstat(filepath.Join(stage, filepath.FromSlash(rel)))
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("Incomplete update archive.")
		}
	}
	return nil
}

func validateTarget(target, platform string) error {
	_, allowed, err := layout(platform)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(target) || target == filepath.Dir(target) {
		return errors.New("Invalid app directory.")
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil || resolved != target {
		return errors.New("App location is linked or unavailable.")
	}
	if platform == "darwin" && !strings.HasSuffix(target, ".app") {
		return errors.New("Expected an app bundle.")
	}
	err = filepath.Walk(target, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if p == target {
			if !info.IsDir() {
				return errors.New("Expected an app directory.")
			}
			return nil
		}
		rel, e := filepath.Rel(target, p)
		if e != nil {
			return e
		}
		rel = filepath.ToSlash(rel)
		if info.IsDir() && !allowed[rel] && validName(rel, allowed) {
			return nil
		}
		if !info.Mode().IsRegular() || !allowed[rel] {
			return errors.New("App directory contains unexpected files. Use a separate update installation.")
		}
		return nil
	})
	if err != nil {
		return err
	}
	for name := range allowed {
		info, e := os.Lstat(filepath.Join(target, filepath.FromSlash(name)))
		if e != nil || !info.Mode().IsRegular() {
			return errors.New("The installed application directory is incomplete.")
		}
	}
	return nil
}

// Install prepares the replacement while the old process is still alive, then
// waits for it to exit. The user's separate encrypted application data is never touched.
func Install(archive, digest, target string, parent int, ready func() error) error {
	platform := runtime.GOOS
	if parent <= 1 {
		return errors.New("Invalid application process.")
	}
	if err := VerifyFile(archive, digest); err != nil {
		return err
	}
	if err := validateTarget(target, platform); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self, err = filepath.EvalSymlinks(self)
	expected := filepath.Join(target, "pingrunner-core")
	if platform == "darwin" {
		expected = filepath.Join(target, "Contents/MacOS/pingrunner-core")
	}
	if err != nil || self != expected {
		return errors.New("The updater must run from the installed Pingrunner bundle.")
	}
	dir := filepath.Dir(target)
	stage, err := os.MkdirTemp(dir, ".pingrunner-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	// macOS codesign identifies bundles by their .app extension.
	prepared := stage
	if platform == "darwin" {
		prepared = filepath.Join(stage, "Pingrunner.app")
		if err = os.Mkdir(prepared, 0755); err != nil {
			return err
		}
	}
	if err = extract(archive, prepared, platform); err != nil {
		return err
	}
	if platform == "darwin" {
		if err = exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", prepared).Run(); err != nil {
			return errors.New("Replacement app signature verification failed.")
		}
		b, err := exec.Command("/usr/libexec/PlistBuddy", "-c", "Print CFBundleIdentifier", filepath.Join(prepared, "Contents/Info.plist")).Output()
		if err != nil || strings.TrimSpace(string(b)) != "org.pingrunner.desktop" {
			return errors.New("Replacement bundle identity differs.")
		}
	}
	if err = ready(); err != nil {
		return err
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		e := syscall.Kill(parent, 0)
		if e == syscall.ESRCH {
			break
		}
		if e != nil {
			return errors.New("Cannot verify the current app has closed.")
		}
		if time.Now().After(deadline) {
			return errors.New("Pingrunner did not exit. No update installed.")
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err = validateTarget(target, platform); err != nil {
		return err
	}
	backup := target + ".previous-" + time.Now().UTC().Format("20060102T150405Z")
	if _, err = os.Lstat(backup); !os.IsNotExist(err) {
		return errors.New("Backup location already exists.")
	}
	if err = os.Rename(target, backup); err != nil {
		return err
	}
	if err = os.Rename(prepared, target); err != nil {
		if rollback := os.Rename(backup, target); rollback != nil {
			return errors.New("Could not restore automatically; the previous app remains in the backup directory.")
		}
		return err
	}
	var cmd *exec.Cmd
	if platform == "darwin" {
		cmd = exec.Command("/usr/bin/open", target)
	} else {
		cmd = exec.Command(filepath.Join(target, "pingrunner"))
	}
	// The update helper is not the new app's parent process for its lifetime.
	if err = cmd.Start(); err != nil {
		// Keep the installed update and backup for manual launch; no data loss.
		return errors.New("Update installed; reopen the app manually.")
	}
	_ = cmd.Process.Release()
	return nil
}
