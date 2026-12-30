//go:build js && wasm

package main

import (
	"syscall/js"

	"pingrunner/policy"
)

func main() {
	phone := js.Global().Get("phoneLayout").Bool()
	d := demo{s: policy.Session{Active: fixture(phone), Generation: 1}, phone: phone}
	js.Global().Set("planRequest", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) != 1 || args[0].Type() != js.TypeString {
			return d.handle("")
		}
		return d.handle(args[0].String())
	}))
	js.Global().Call("startPingrunner")
	select {}
}
