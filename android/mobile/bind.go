//go:build android

// Package mobile is bound alongside libbox, never as a second Go runtime.
package mobile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
	"pingrunner/checks"
	"pingrunner/policy"
)

var testing sync.Mutex

func start(_ string, data []byte, _ int) (io.Closer, error) {
	ctx := include.Context(context.Background())
	options, err := json.UnmarshalExtendedContext[option.Options](ctx, data)
	if err != nil {
		return nil, errors.New("invalid fixture configuration")
	}
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	if err != nil {
		return nil, errors.New("could not initialize local engine")
	}
	if err = instance.Start(); err != nil {
		return nil, errors.New("local engine could not start; check the lab ports")
	}
	return instance, nil
}

// Test the actual mobile build. Parsing an endpoint is not enrollment. This
// path has no controller socket, does not save configs and never opens a VPN.
func Run() (string, error) {
	if !testing.TryLock() {
		return "", errors.New("another test is running")
	}
	defer testing.Unlock()
	if libbox.ParseConfig(`{"endpoints":[{"type":"tailscale","tag":"peer","hostname":"pingrunner-lab","accept_routes":false}],"dns":{"servers":[{"type":"tailscale","tag":"private","endpoint":"peer"}]}}`) != nil {
		return "", errors.New("private endpoint configuration was not recognized")
	}
	report, err := checks.Run("sing-box", start)
	if err != nil {
		return "", err
	}
	return report + "\nTailscale configuration parsed. No enrollment or peer test.", nil
}

func Inspect(data []byte) (string, error) {
	inv, err := policy.Inspect(bytes.NewReader(data))
	if err != nil {
		return "", policy.ErrProfile
	}
	prefs := policy.Plan{Preferences: policy.Preferences{Regions: map[string]bool{"HK": true, "US": true}}}
	favorites, doubled := 0, 0
	for _, s := range inv.Servers {
		if prefs.Favorite(s) {
			favorites++
		}
		if s.Rate == "2" {
			doubled++
		}
	}
	return fmt.Sprintf("%d servers · %d groups · %d rules\n%d US/HK favorites · %d at 2× excluded\n%d unchecked identities · %d fingerprints to verify · %d geographic rules\nInventory only. Nothing has been activated or saved.", len(inv.Servers), inv.Groups, inv.Rules, favorites, doubled, inv.Skipped, inv.Pinned, inv.Geographic), nil
}
