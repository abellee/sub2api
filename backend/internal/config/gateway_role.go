package config

import "os"

// GatewayOnly enables the separately wired, loopback-only text gateway.
func GatewayOnly() bool { return os.Getenv("SUB2API_ROLE") == "gateway" }

func RestrictedTrial() bool {
	return GatewayOnly() && os.Getenv("GATEWAY_TRIAL_ALLOW_PUBLIC") != "true"
}
