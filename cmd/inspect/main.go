// Command inspect reports aggregate compatibility facts, never node names or credentials.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"pingrunner/desktop"
	"pingrunner/policy"
)

func main() {
	var source desktop.Source
	var err error
	if len(os.Args) == 2 && os.Args[1] == "--verge" {
		data := os.Getenv("XDG_DATA_HOME")
		if data == "" {
			home, e := os.UserHomeDir()
			if e != nil {
				os.Exit(1)
			}
			data = filepath.Join(home, ".local", "share")
		}
		source, err = desktop.Discover(filepath.Join(data, "io.github.clash-verge-rev.clash-verge-rev"))
	} else if len(os.Args) == 1 {
		source.Inventory, err = policy.Inspect(os.Stdin)
	} else {
		fmt.Fprintln(os.Stderr, "Usage: inspect --verge   or   inspect < profile.yaml")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, policy.ErrProfile)
		os.Exit(1)
	}
	inv := source.Inventory
	p := policy.Plan{Preferences: policy.Preferences{Regions: map[string]bool{"US": true, "HK": true}}}
	var doubled, favorites, trojan, anytls, eligible int
	for _, s := range inv.Servers {
		if p.Favorite(s) {
			favorites++
			if s.Eligible {
				eligible++
			}
		}
		if s.Rate == "2" {
			doubled++
		}
		if s.Protocol == "trojan" {
			trojan++
		} else {
			anytls++
		}
	}
	fmt.Println("Inventory only · no network requests or configuration changes")
	fmt.Printf("Refresh link detected: %t · servers: %d (Trojan: %d, AnyTLS: %d)\n", source.Refreshable, len(inv.Servers), trojan, anytls)
	fmt.Printf("US/HK favorites: %d · in provider Auto: %d · 2× excluded worldwide: %d\n", favorites, eligible, doubled)
	fmt.Printf("Groups: %d · rules: %d · no-resolve: %d · geographic: %d · DNS: %t · sniffer: %t\n", inv.Groups, inv.Rules, inv.NoResolve, inv.Geographic, inv.DNS, inv.Sniffer)
	fmt.Printf("Unchecked identities: %d · fingerprints to verify: %d · ambiguous identities: %d\n", inv.Skipped, inv.Pinned, inv.Collisions)
}
