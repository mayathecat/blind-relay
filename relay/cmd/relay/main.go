// Command relay runs the relay server and its admin commands. Run "relay help".
package main

import (
	"os"

	"relay"
)

func main() {
	os.Exit(relay.Main(os.Args[1:], os.Stdout, os.Stderr))
}
