// Peekdown is a Markdown viewer, rewritten in Go on mygo's native UI.
package main

import "github.com/windedge/peekdown/internal/app"

func main() {
	app.StartPprof()
	defer app.StopPprof()
	app.Run()
}
