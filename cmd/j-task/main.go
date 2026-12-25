// j-task is a small CLI-first, agent-friendly task tracker spanning many
// projects. This package only parses arguments and renders output; all
// data operations live in internal/service.
package main

import (
	"fmt"
	"os"
)

// version is stamped at build time (-X main.version=<commit>).
var version string

func main() {
	app, err := newApp(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "j-task:", err)
		os.Exit(1)
	}
	app.Main()
}
