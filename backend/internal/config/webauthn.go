package config

import (
	"fmt"
	"net/url"
	"strings"
)

func (c WebAuthnConfig) RelyingPartyIDs() []string {
	return append([]string{c.RPID}, c.AdditionalRPIDs...)
}

// Each explicitly allowed origin belongs to the most specific configured RP.
func (c WebAuthnConfig) RelyingParties() map[string][]string {
	parties := make(map[string][]string)
	for _, origin := range c.RPOrigins {
		u, err := url.Parse(origin)
		if err != nil {
			continue
		}
		selected := ""
		for _, id := range c.RelyingPartyIDs() {
			if (u.Hostname() == id || strings.HasSuffix(u.Hostname(), "."+id)) && len(id) > len(selected) {
				selected = id
			}
		}
		if selected != "" {
			parties[selected] = append(parties[selected], origin)
		}
	}
	return parties
}

func (c *WebAuthnConfig) validate() error {
	c.RPDisplayName = strings.TrimSpace(c.RPDisplayName)
	c.RPID = strings.ToLower(strings.TrimSpace(c.RPID))
	c.AdditionalRPIDs = normalizeStringSlice(c.AdditionalRPIDs)
	for i, id := range c.AdditionalRPIDs {
		c.AdditionalRPIDs[i] = strings.ToLower(id)
	}
	c.RPOrigins = normalizeStringSlice(c.RPOrigins)
	if c.RPDisplayName == "" {
		return fmt.Errorf("webauthn.rp_display_name is required when passkeys are enabled")
	}
	if c.RPID == "" {
		return fmt.Errorf("webauthn.rp_id is required when passkeys are enabled")
	}
	for _, id := range c.RelyingPartyIDs() {
		if strings.Contains(id, "://") || strings.ContainsAny(id, "/:") {
			return fmt.Errorf("webauthn.rp_id and additional_rp_ids must be a domain without scheme, port, or path")
		}
	}
	if len(c.RPOrigins) == 0 {
		return fmt.Errorf("webauthn.rp_origins must contain at least one origin when passkeys are enabled")
	}
	for i, origin := range c.RPOrigins {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return fmt.Errorf("webauthn.rp_origins contains invalid origin %q", origin)
		}
		if u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" {
			return fmt.Errorf("webauthn.rp_origins entry %q must not include userinfo, path, query, or fragment", origin)
		}
		u.Scheme = strings.ToLower(u.Scheme)
		u.Host = strings.ToLower(u.Host)
		host := u.Hostname()
		localDevelopment := host == "localhost" || host == "127.0.0.1" || host == "::1"
		if u.Scheme != "https" && (u.Scheme != "http" || !localDevelopment) {
			return fmt.Errorf("webauthn.rp_origins entry %q must use HTTPS (HTTP is allowed only for localhost)", origin)
		}
		matched := false
		for _, id := range c.RelyingPartyIDs() {
			matched = matched || host == id || strings.HasSuffix(host, "."+id)
		}
		if !matched {
			return fmt.Errorf("webauthn.rp_origins entry %q is not within relying party ID configuration", origin)
		}
		c.RPOrigins[i] = u.Scheme + "://" + u.Host
	}
	parties := c.RelyingParties()
	for _, id := range c.RelyingPartyIDs() {
		if len(parties[id]) == 0 {
			return fmt.Errorf("webauthn.rp_origins must contain an origin for relying party ID %q", id)
		}
	}
	return nil
}
