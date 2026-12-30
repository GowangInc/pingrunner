//go:build integration && linux

package checks

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"pingrunner/policy"
)

var mihomo = flag.String("mihomo", "", "locked Mihomo executable")
var singBox = flag.String("box", "", "locked sing-box executable")

type process struct {
	cmd  *exec.Cmd
	done chan error
}

func (p process) Close() error {
	if err := p.cmd.Process.Signal(os.Interrupt); err != nil {
		return err
	}
	select {
	case err := <-p.done:
		return err
	case <-time.After(2 * time.Second):
		p.cmd.Process.Kill()
		<-p.done
		return errors.New("fixture did not stop")
	}
}

func launch(t *testing.T) Start {
	return func(engine string, config []byte, port int) (io.Closer, error) {
		dir := t.TempDir()
		cmd := exec.Command(*singBox, "run", "-D", dir, "-c", "stdin", "--disable-color")
		if engine == "mihomo" {
			cmd = exec.Command(*mihomo, "-d", dir, "-f", "/dev/stdin")
		}
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "TMPDIR=" + dir, "XDG_CACHE_HOME=" + dir, "GODEBUG=netdns=go"}
		cmd.Stdin = bytes.NewReader(config)
		var logs bytes.Buffer
		cmd.Stderr = &logs
		cmd.Stdout = &logs
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		p := process{cmd, make(chan error, 1)}
		go func() { p.done <- cmd.Wait() }()
		timer := time.NewTimer(4 * time.Second)
		defer timer.Stop()
		tick := time.NewTicker(15 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-p.done:
				// Engine errors may contain credential-bearing config fragments.
				for _, term := range []string{"unknown field", "invalid argument", "no such file", "permission denied", "not allowed", "invalid config", "invalid certificate", "failed to parse", "unsupported", "unmarshal", "already in use", "duplicate", "GeoIP", "EOF"} {
					if bytes.Contains(logs.Bytes(), []byte(term)) {
						return nil, fmt.Errorf("%s failed at startup (%s)", engine, term)
					}
				}
				return nil, fmt.Errorf("%s exited before readiness", engine)
			case <-timer.C:
				p.Close()
				return nil, fmt.Errorf("%s fixture never became ready", engine)
			case <-tick.C:
				// Mihomo accepts sockets before it starts routing. Require the
				// loopback observer's reply before counting any test traffic.
				if port == clientPort {
					if via, err := exchange(clientPort, local, false); err == nil && via == policy.Direct {
						return p, nil
					}
					continue
				}
				c, err := net.DialTimeout("tcp4", addr(local, port), time.Millisecond*100)
				if err == nil {
					c.Close()
					return p, nil
				}
			}
		}
	}
}

func TestEngineParity(t *testing.T) {
	interfaces, err := net.Interfaces()
	if err != nil || len(interfaces) != 1 || interfaces[0].Flags&net.FlagLoopback == 0 {
		t.Fatal("requires a loopback-only network namespace; run make parity")
	}
	if !filepath.IsAbs(*mihomo) || !filepath.IsAbs(*singBox) {
		t.Fatal("use absolute paths for both engines")
	}
	for _, engine := range []string{"mihomo", "sing-box"} {
		t.Run(engine, func(t *testing.T) {
			report, err := Run(engine, launch(t))
			if err != nil {
				t.Fatal(err)
			}
			t.Log(report)
		})
	}
}
