package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

var version = "dev"

type config struct {
	listen, database, pid, key, publicURL, notifyURL string
	lifetime                                         time.Duration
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

func loadConfig() (config, error) {
	c := config{listen: env("LISTEN", "127.0.0.1:18200"), database: env("DB", "payd.db"), pid: env("PID", ""), publicURL: strings.TrimRight(env("PUBLIC_URL", ""), "/"), notifyURL: env("NOTIFY_URL", "")}
	if !token.MatchString(c.pid) {
		return c, errors.New("invalid PAYD_PID")
	}
	var err error
	c.key, err = secret("KEY")
	if err != nil || len(c.key) < 32 {
		return c, errors.New("PAYD_KEY_FILE must contain a random key of at least 32 characters")
	}
	for name, s := range map[string]string{"PUBLIC_URL": c.publicURL, "NOTIFY_URL": c.notifyURL} {
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return c, fmt.Errorf("invalid PAYD_%s", name)
		}
	}
	c.lifetime, err = time.ParseDuration(env("TTL", "30m"))
	if err != nil || c.lifetime < time.Minute || c.lifetime > 24*time.Hour {
		return c, errors.New("invalid PAYD_TTL (1m to 24h)")
	}
	return c, nil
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
	c, err := loadConfig()
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	channels := map[string]provider{}
	if id := env("ALIPAY_APP_ID", ""); id != "" {
		channels["alipay"], err = newAlipay(id, client)
		if err != nil {
			return err
		}
	}
	if id := env("WXPAY_APP_ID", ""); id != "" {
		channels["wxpay"], err = newWechat(id, client)
		if err != nil {
			return err
		}
	}
	if len(channels) == 0 {
		return errors.New("configure at least one payment channel")
	}
	db, err := openDB(c.database, c.pid)
	if err != nil {
		return err
	}
	defer db.Close()
	s := &service{config: c, db: db, channels: channels, client: client}
	server := &http.Server{Addr: c.listen, Handler: s.routes(), ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var workers sync.WaitGroup
	for _, job := range []func(context.Context) error{s.deliver, s.reconcile} {
		workers.Go(func() { s.work(ctx, job) })
	}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	log.Printf("payd %s listening on %s", version, c.listen)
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
