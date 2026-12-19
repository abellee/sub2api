package qualityd

// Classify a single attempt. The outer HTTP code of a recovered request does not describe the failed upstream.
func Cause(owner, phase, kind string, code int, business, canceled bool) string {
	if canceled || code == 499 || owner == "client" || phase == "request" || phase == "auth" {
		return "client"
	}
	switch kind {
	case "invalid_request_error", "context_length_exceeded", "insufficient_balance", "user_balance_insufficient", "invalid_api_key_error", "permission_error", "content_policy_violation", "cyber_policy_session_blocked":
		return "client"
	}
	if owner == "platform" || business || phase == "routing" || phase == "internal" {
		return "platform"
	}
	if owner == "provider" && interrupted(kind) {
		return "provider"
	}
	if owner == "provider" && (kind == "server_error" || kind == "rate_limit_exceeded") {
		return "provider"
	}
	if owner == "provider" && (phase == "account_auth" || code == 429 || code >= 500 && code < 600) {
		return "provider"
	}
	return "unknown"
}
func (v *Live) Count(cause string) {
	switch cause {
	case "client":
		v.Client++
	case "provider":
		v.Failures++
	case "platform":
		v.Platform++
	default:
		v.Unknown++
	}
}

func interrupted(kind string) bool {
	switch kind {
	case "stream_read_error", "stream_timeout", "stream_incomplete", "upstream_http2_stream_error", "upstream_stream_read_error", "upstream_stream_truncated":
		return true
	}
	return false
}
func (v *Live) CountAttempt(owner, phase, kind string, code int, business, canceled bool) {
	cause := Cause(owner, phase, kind, code, business, canceled)
	v.Count(cause)
	if cause != "provider" {
		return
	}
	if code == 429 || kind == "rate_limit_exceeded" {
		v.Limited++
	}
	if interrupted(kind) {
		v.Interrupted++
	}
}
