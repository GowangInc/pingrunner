//go:build pingrunner

// The host owns this child and its anonymous pipes. EOF stops all routing.
package main

import (
	"bufio"
	"fmt"
	"os"

	"pingrunner/engine"
)

func main() {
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
