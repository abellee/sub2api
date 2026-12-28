package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/schedulerd"
)

var Version = "dev"

func main() {
	token := os.Getenv("SCHEDULERD_TOKEN")
	if len(token) < 32 {
		log.Fatal("SCHEDULERD_TOKEN requires at least 32 bytes")
	}
	addr := os.Getenv("SCHEDULERD_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:18117"
	}
	server := &http.Server{Addr: addr, Handler: schedulerd.Handler(token, Version), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	log.Printf("schedulerd %s listening on %s", Version, addr)
	log.Fatal(server.ListenAndServe())
}
