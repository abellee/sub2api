// gatewayctl uses the backend Redis configuration and works even when HTTP is down.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/gatewaytrial"
	"github.com/Wei-Shaw/sub2api/internal/repository"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(args []string) error {
	var p gatewaytrial.Policy
	switch {
	case len(args) == 1 && args[0] == "status":
	case len(args) == 2 && args[0] == "switch" && (args[1] == gatewaytrial.Builtin || args[1] == gatewaytrial.Standalone || args[1] == gatewaytrial.Wave):
		p.Mode = args[1]
	case len(args) == 3 && args[0] == "switch" && args[1] == gatewaytrial.Canary:
		p.Mode = args[1]
		p.Percent, _ = strconv.Atoi(args[2])
	case len(args) >= 3 && args[0] == "switch" && args[1] == gatewaytrial.Users:
		p.Mode = args[1]
		for _, arg := range args[2:] {
			id, err := strconv.ParseInt(arg, 10, 64)
			if err != nil {
				return gatewaytrial.ErrPolicy
			}
			p.Users = append(p.Users, id)
		}
	default:
		return fmt.Errorf("usage: gatewayctl status | switch builtin | switch users 2 | switch canary PERCENT | switch wave | switch standalone")
	}
	cfg, err := config.LoadForBootstrap()
	if err != nil {
		return err
	}
	r := repository.ProvideRedis(cfg)
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if p.Mode != "" {
		if err := gatewaytrial.Switch(ctx, r, p); err != nil {
			return err
		}
	}
	st, err := gatewaytrial.Current(ctx, r)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(st)
}
