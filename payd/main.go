package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

var version = "dev"

type config struct {
	database, pid, key, publicURL, notifyURL string
	lifetime                                 time.Duration
}

func env(name, fallback string) string {
	if s := strings.TrimSpace(os.Getenv("PAYD_" + name)); s != "" {
		return s
	}
	return fallback
}

func secret(name string) (string, error) {
	b, err := os.ReadFile(env(name+"_FILE", ""))
	if err != nil || len(strings.TrimSpace(string(b))) == 0 {
		return "", fmt.Errorf("check PAYD_%s_FILE", name)
	}
	return strings.TrimSpace(string(b)), nil
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "health" {
		client := http.Client{Timeout: 3 * time.Second}
		resp, err := client.Get("http://127.0.0.1:18200/health")
		if err != nil || resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		resp.Body.Close()
		return
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	listen := env("LISTEN", "127.0.0.1:18200")
	db, err := openDB(env("DB", "payd.db"), "")
	if err != nil {
		return err
	}
	defer db.Close()
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	m, err := newManager(db, client)
	if err != nil {
		return err
	}
	server := &http.Server{Addr: listen, Handler: m, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var workers sync.WaitGroup
	for _, job := range []func(*service, context.Context) error{(*service).deliver, (*service).reconcile} {
		workers.Go(func() {
			work(ctx, func(ctx context.Context) error {
				m.mu.RLock()
				defer m.mu.RUnlock()
				if m.active == nil {
					return sql.ErrNoRows
				}
				return job(m.active, ctx)
			})
		})
	}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	log.Printf("payd %s listening on %s", version, listen)
	select {
	case err = <-done:
		stop()
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err = server.Shutdown(shutdown)
	}
	workers.Wait()
	return err
}
