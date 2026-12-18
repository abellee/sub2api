package main

import (
	"context"
	"flag"
	"github.com/Wei-Shaw/sub2api/internal/qualityd"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

var Version, Commit, Date string

func main() {
	addr := flag.String("listen", "127.0.0.1:18106", "HTTP listen address")
	path := flag.String("sqlite-path", "quality.db", "SQLite path")
	origin := flag.String("dev-auth-origin", "", "Local preview only: fixed admin API origin")
	flag.Parse()
	token := os.Getenv("QUALITYD_TOKEN")
	if len(token) < 32 && *origin == "" {
		log.Fatal("QUALITYD_TOKEN must contain at least 32 characters")
	}
	if *origin != "" && (*addr != "127.0.0.1:18106" || *origin != "https://llmfree.work") {
		log.Fatal("dev preview restricted to loopback and production admin verification")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	s, err := qualityd.Open(ctx, *path, token, *origin)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	go s.Run()
	srv := http.Server{Addr: *addr, Handler: s, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 40 * time.Second}
	go func() {
		<-ctx.Done()
		stop, done := context.WithTimeout(context.Background(), 15*time.Second)
		defer done()
		_ = srv.Shutdown(stop)
	}()
	log.Print("qualityd ", Version, " ", Commit, " ", *addr)
	if err = srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
