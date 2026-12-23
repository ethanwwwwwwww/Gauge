//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gauge-win/internal/usage"
)

func main() {
	store := usage.NewStore()
	if err := store.StartHTTPServer(usage.DefaultSyncAddr); err != nil {
		fmt.Fprintf(os.Stderr, "启动本地服务失败 (%s): %v\n", usage.DefaultSyncAddr, err)
		os.Exit(1)
	}
	defer store.StopHTTPServer()

	store.RefreshAll(0)
	go store.ScanLocal(0)

	fmt.Printf("Gauge 本地服务已启动: http://%s/\n", usage.DefaultSyncAddr)
	fmt.Println("提示: 原生托盘界面仅在 Windows 编译版本 (GOOS=windows) 启用。")

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	for {
		select {
		case <-ticker.C:
			store.RefreshAll(usage.PollInterval)
			go store.ScanLocal(usage.PollInterval)
		case <-sig:
			return
		}
	}
}
