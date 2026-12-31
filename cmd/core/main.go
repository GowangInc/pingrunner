//go:build pingrunner

// The host owns this child and its anonymous pipes. EOF stops all routing.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"pingrunner/updates"
	"runtime"
	"strconv"

	"pingrunner/engine"
)

func main() {
	if len(os.Args) > 1 {
		args := os.Args[1:]
		var result any
		var err error
		switch {
		case len(args) == 1 && args[0] == "--update-check":
			result, err = updates.Check(runtime.GOOS, updates.Version)
		case len(args) == 4 && args[0] == "--update-download":
			result, err = updates.Download(runtime.GOOS, updates.Version, args[1], args[2], args[3], func(message string) {
				fmt.Println(message)
			})
		case len(args) == 5 && args[0] == "--update-install":
			var parent int
			parent, err = strconv.Atoi(args[4])
			if err == nil {
				err = updates.Install(args[1], args[2], args[3], parent, func() error { _, e := fmt.Fprintln(os.Stdout, `{"ready":true}`); return e })
			}
			result = map[string]bool{"installed": err == nil}
		default:
			err = fmt.Errorf("Unsupported native operation.")
		}
		if err != nil {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"error": err.Error()})
			os.Exit(1)
		}
		_ = json.NewEncoder(os.Stdout).Encode(result)
		return
	}

	client := engine.New(false)
	defer client.Close()
	input := bufio.NewScanner(os.Stdin)
	input.Buffer(nil, engine.MaxRequest+1)
	for input.Scan() {
		if _, err := fmt.Fprintln(os.Stdout, client.Request(input.Text())); err != nil {
			return
		}
	}
}
