package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Only Responses creation has a response.create equivalent. Keep subresources,
// background jobs and alternate-host retries on their original HTTP path.
func (s *OpenAIGatewayService) resolveOpenAIResponsesTransport(ctx context.Context, c *gin.Context, account *Account, body []byte, client OpenAIClientTransport) OpenAIWSProtocolDecision {
	decision := s.getOpenAIWSProtocolResolver().Resolve(account)
	if client != OpenAIClientTransportHTTP || decision.Transport != OpenAIUpstreamTransportResponsesWebsocketV2 ||
		account.Extra["openai_ws_http_compat"] != true {
		return resolveOpenAIWSDecisionByClientTransport(decision, client)
	}
	mode := account.ResolveOpenAIResponsesWebSocketV2Mode(OpenAIWSIngressModeOff)
	filtered, _ := ctx.Value(requestFilteredKey{}).(bool)
	if mode == OpenAIWSIngressModeOff || mode == OpenAIWSIngressModeHTTPBridge || filtered ||
		openAIResponsesRequestPathSuffix(c) != "" || gjson.GetBytes(body, "background").Bool() {
		return openAIWSHTTPDecision("client_protocol_http")
	}
	decision.httpCompat = true
	decision.dedicated = mode == OpenAIWSIngressModePassthrough && s.cfg != nil && s.cfg.Gateway.OpenAIWS.ModeRouterV2Enabled
	return decision
}

// Keep the HTTP endpoint's response conversion, first-output timeout, failure
// handling and usage accounting. Only the upstream transport changes.
func (s *OpenAIGatewayService) doOpenAIResponsesUpstream(c *gin.Context, req *http.Request, proxyURL string, account *Account, token string, decision OpenAIWSProtocolDecision, promptCacheKey, scope string, isCodexCLI bool) (*http.Response, error) {
	if !decision.httpCompat {
		return s.doOpenAIUpstream(req, proxyURL, account)
	}
	defer req.Body.Close()
	var payload map[string]any
	decoder := json.NewDecoder(req.Body)
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		return nil, err
	}
	payload["stream"] = true
	model := openAIWSPayloadString(payload, "model")
	ctx, cancel := context.WithCancel(req.Context())
	turn, err := s.startOpenAIWSResponse(ctx, c, account, payload, promptCacheKey, scope, token, decision, isCodexCLI, true, model, 1, "", nil, req.Header)
	if err != nil {
		cancel()
		return nil, err
	}
	stream := &openAIWSHTTPStream{
		turn: turn, cancel: cancel, service: s, groupID: getOpenAIGroupIDFromContext(c),
	}
	// Resolve a rejected create before committing a successful HTTP status.
	first, kind, err := stream.next()
	if err != nil {
		stream.Close()
		return nil, err
	}
	headers := turn.lease.HandshakeHeaders()
	if headers == nil {
		headers = make(http.Header)
	}
	// A pooled handshake's request ID belongs to the connection, not this turn.
	for _, key := range []string{
		"Upgrade", "Connection", "Sec-WebSocket-Accept", "Sec-WebSocket-Extensions",
		"Sec-WebSocket-Protocol", "Content-Encoding", "Content-Length", "X-Request-Id",
	} {
		headers.Del(key)
	}
	resp := &http.Response{StatusCode: http.StatusOK, Header: headers, Request: req, Body: stream, ContentLength: -1}
	if kind == "error" {
		stream.Close()
		resp.StatusCode = openAIWSErrorHTTPStatus(first)
		headers.Set("Content-Type", "application/json")
		resp.Body = io.NopCloser(bytes.NewReader(first))
		return resp, nil
	}
	headers.Set("Content-Type", "text/event-stream")
	if stream.responseID != "" {
		headers.Set("X-Request-Id", stream.responseID)
	}
	stream.enqueue(first)
	return resp, nil
}

// Read one WS event at a time so the existing SSE consumers provide backpressure.
// Close may interrupt a pending Read from a timeout or a disconnected client.
type openAIWSHTTPStream struct {
	turn       *openAIWSResponse
	cancel     context.CancelFunc
	service    *OpenAIGatewayService
	groupID    int64
	mu         sync.Mutex
	buffer     bytes.Buffer
	pending    [][]byte
	responseID string
	done       bool
}

func (r *openAIWSHTTPStream) next() ([]byte, string, error) {
	turn := r.turn
	var message []byte
	if len(r.pending) > 0 {
		message, r.pending = r.pending[0], r.pending[1:]
	} else {
		var err error
		message, err = turn.lease.ReadMessageWithContextTimeout(turn.ctx, r.service.openAIWSReadTimeout())
		if err != nil {
			turn.latency.Done(0, true)
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return nil, "", err
		}
		if docs, repaired := splitOpenAIConcatenatedJSONDocuments(message); repaired {
			message, r.pending = docs[0], docs[1:]
		}
	}
	if !json.Valid(message) {
		return nil, "", errors.New("invalid upstream WebSocket event")
	}
	kind, id, _ := parseOpenAIWSEventEnvelope(message)
	turn.timer.firstResponse()
	turn.latency.Mark("first_stream_event")
	if isOpenAIWSTokenEvent(kind) {
		turn.latency.Mark("first_semantic_output")
	}
	if r.responseID == "" {
		r.responseID = id
	}
	if kind == "error" {
		r.done = true
	} else if isOpenAIWSTerminalEvent(kind) {
		r.done = true
		turn.cleanExit = len(r.pending) == 0
		if turn.cleanExit {
			r.service.bindOpenAIWSConnection(turn, r.groupID, r.responseID)
		}
	}
	return message, kind, nil
}

func (r *openAIWSHTTPStream) enqueue(message []byte) {
	r.buffer.WriteString("data: ")
	if bytes.ContainsAny(message, "\r\n") {
		_ = json.Compact(&r.buffer, message)
	} else {
		r.buffer.Write(message)
	}
	r.buffer.WriteString("\n\n")
}

func (r *openAIWSHTTPStream) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.buffer.Len() == 0 && !r.done {
		message, _, err := r.next()
		if err != nil {
			r.done = true
			return 0, err
		}
		r.enqueue(message)
	}
	return r.buffer.Read(p)
}

func (r *openAIWSHTTPStream) Close() error {
	r.cancel()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.turn != nil {
		r.done = true
		r.turn.close()
		r.turn = nil
	}
	return nil
}
