//go:build windows

package main

import (
	"gauge-win/internal/usage"
	"gauge-win/internal/winui"
)

func main() {
	store := usage.NewStore()
	_ = store.StartHTTPServer(usage.DefaultSyncAddr)
	defer store.StopHTTPServer()

	app := winui.NewTrayApp(store)
	_ = app.Run()
}
