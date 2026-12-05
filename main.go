package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"gacha-bench/internal/bench"
	"gacha-bench/internal/server"
)

//go:embed web
var webFS embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:47621", "监听地址")
	data := flag.String("data", "", "数据目录，默认在用户配置目录下的 gacha-bench")
	flag.Parse()

	dir := *data
	if dir == "" {
		dir = os.Getenv("GACHA_BENCH_DATA")
	}
	if dir == "" {
		if cfg, err := os.UserConfigDir(); err == nil {
			dir = filepath.Join(cfg, "gacha-bench")
		} else {
			dir = "gacha-bench-data"
		}
	}

	app, err := bench.Open(dir)
	if err != nil {
		log.Fatal(err)
	}
	app.Start()

	assets, err := fs.Sub(webFS, "web")
	if err != nil {
		_ = app.Close()
		log.Fatal(err)
	}
	h := server.New(app, assets)
	open := displayURL(*addr)
	if !isLoopback(*addr) {
		tok, err := app.LANToken()
		if err != nil {
			_ = app.Close()
			log.Fatal(err)
		}
		h.EnableLAN(tok)
		open += "/?k=" + url.QueryEscape(tok)
	}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           h.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	log.Printf("抽卡回看台 %s", bench.Version)
	log.Printf("打开  %s", open)
	log.Printf("数据  %s", app.DataDir)
	if !isLoopback(*addr) {
		log.Printf("当前监听不在回环地址上。没有启动日志里的口令，不能读图、改分类或看到图床设置。")
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	select {
	case <-stop:
		log.Printf("正在退出")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			_ = app.Close()
			log.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	_ = app.Close()
}

func displayURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		return false
	}
	if stringsEqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func stringsEqualFold(a, b string) bool {
	return len(a) == len(b) && equalFold(a, b)
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}
