// Command ipv6d serves the local socket provided by systemd.
package main

import (
	"context"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func main() {
	cidr := flag.String("cidr", "", "permitted IPv6 subnet")
	dev := flag.String("device", "", "permitted network interface")
	flag.Parse()
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) || os.Getenv("LISTEN_FDS") != "1" {
		log.Fatal("expected one systemd socket")
	}
	f := os.NewFile(3, "ipv6d")
	l, err := net.FileListener(f)
	if err != nil {
		log.Fatal(err)
	}
	if err = f.Close(); err != nil {
		log.Fatal(err)
	}
	if l.Addr().Network() != "unix" {
		log.Fatal("local socket required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err = service.ServeIPv6Manager(ctx, l, "/var/lib/sub2api-ipv6d/pool.json", *cidr, *dev); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
