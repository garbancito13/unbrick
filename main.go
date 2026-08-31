// Command unbrick is a lightweight system state snapshot/diff/restore tool
// for Debian/Ubuntu systems.
package main

import "github.com/garbancito13/unbrick/cmd"

// version is overridden at build time via:
//
//	go build -ldflags="-X main.version=1.2.3"
var version = "dev"

func main() {
	cmd.SetVersion(version)
	cmd.Execute()
}
