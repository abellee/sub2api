package relay

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type creativeReferences map[string]struct {
	MIME string `json:"mime"`
	Size int64  `json:"size"`
}

// Inspect only explicit format rejections on create. A download failure, bad
// signature, content violation or an ambiguous acceptance is not a retry signal.
var (
	linkRejected   = regexp.MustCompile(`(?:unsupported|not supported|does not support|cannot accept|not allowed|unknown (?:field|name)|不支持|不接受|不允许)`)
	linkField      = regexp.MustCompile(`\b(?:urls?|uris?|file ?data|file ?uri|links?)\b|链接|地址`)
	inlineRequired = regexp.MustCompile(`(?:require[ds]?|only|must|expect(?:ed|s)?|please (?:use|provide)|需要|只能|仅支持|必须).{0,50}(?:base64|b64|inline ?data|data ur[il])|(?:base64|b64|inline ?data|data ur[il]).{0,32}(?:required|only|is supported|格式才支持)`)
)

func creativeRejection(schema *Schema, status int, body []byte) string {
	if (status != 400 && status != 415 && status != 422) || len(body) > 64<<10 {
		return ""
	}
	message := string(body)
	if json.Valid(body) {
		var fields map[string]any
		if json.Unmarshal(body, &fields) != nil {
			return ""
		}
		for _, key := range []string{schema.Response.TaskID, "id", "task_id", "request_id", "data.id", "data.task_id", "data.request_id"} {
			if key == "" {
				continue
			}
			if value, ok := ResolvePath(fields, key); ok && value != nil && value != "" {
				return ""
			}
		}
		// Do not match a prompt or request echoed alongside an unrelated error.
		var parts []string
		for _, key := range []string{"error", "error.code", "error.type", "error.message", "error.param", "error.detail", "message", "code", "detail", "param", "error_message", schema.Response.ErrorMessage} {
			if key == "" {
				continue
			}
			v, _ := ResolvePath(fields, key)
			if text, ok := v.(string); ok {
				parts = append(parts, text)
			}
		}
		message = strings.Join(parts, " ")
	}
	msg := strings.NewReplacer("_", " ", "-", " ", "\n", " ").Replace(strings.ToLower(message))
	if strings.Contains(msg, "response format") || strings.Contains(msg, "responseformat") || strings.Contains(msg, "返回格式") {
		rejectsURL := strings.Contains(msg, "url") && linkRejected.MatchString(msg)
		needsB64 := strings.Contains(msg, "b64 json") && (inlineRequired.MatchString(msg) || strings.Contains(msg, "supported values") || strings.Contains(msg, "only"))
		if rejectsURL || needsB64 {
			return "output"
		}
		return ""
	}
	if strings.Contains(msg, "b64 json") {
		return ""
	}
	if inlineRequired.MatchString(msg) {
		return "input"
	}
	if linkRejected.MatchString(msg) && linkField.MatchString(msg) {
		for _, other := range []string{"mime", "image format", "media type", "file type", "resolution", "aspect ratio", "signature", "expired", "download", "fetch", "图片格式", "文件类型", "过期"} {
			if strings.Contains(msg, other) {
				return ""
			}
		}
		return "input"
	}
	return ""
}

// Fetch only the exact references probed by MCP. Validate the address at dial
// time because the task can be queued long after the original DNS lookup.
func newCreativeClient() *http.Client {
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, addr string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(addr)
		ip := ap.Addr().Unmap()
		if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || cgnat.Contains(ip) || (ip.Is4() && ip.As4()[0] == 0) {
			return errors.New("non-public creative reference")
		}
		return nil
	}}
	return &http.Client{Transport: &http.Transport{DialContext: dialer.DialContext, IdleConnTimeout: 30 * time.Second, MaxIdleConns: 16, DisableCompression: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (refs creativeReferences) writeMedia(ctx context.Context, client *http.Client, w io.Writer, link string, gemini bool) error {
	hash := sha256.Sum256([]byte(link))
	ref, ok := refs[fmt.Sprintf("%x", hash[:16])]
	if !ok || ref.Size <= 0 {
		return errors.New("missing or invalid creative reference metadata")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil || (req.URL.Port() != "" && req.URL.Port() != "443") {
		return errors.New("invalid creative reference URL")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || (resp.ContentLength >= 0 && resp.ContentLength != ref.Size) {
		return errors.New("creative reference unavailable or changed")
	}
	prefix, suffix := fmt.Sprintf(`"data:%s;base64,`, ref.MIME), `"`
	if gemini {
		prefix, suffix = fmt.Sprintf(`{"inlineData":{"mimeType":%q,"data":"`, ref.MIME), `"}}`
	}
	if _, err = io.WriteString(w, prefix); err != nil {
		return err
	}
	encoder := base64.NewEncoder(base64.StdEncoding, w)
	n, err := io.Copy(encoder, io.LimitReader(resp.Body, ref.Size+1))
	if err != nil {
		return err
	}
	if n != ref.Size {
		return errors.New("creative reference size changed")
	}
	if err = encoder.Close(); err != nil {
		return err
	}
	_, err = io.WriteString(w, suffix)
	return err
}

func (t *Tracker) prepareCreativeRetry(ctx context.Context, task *Task, mode string) error {
	r, _, err := t.store.requestReader(task)
	if err != nil {
		return err
	}
	defer r.Close()
	refs := *task.Request.Creative
	changed := false
	parser := jsonStream{r: bufio.NewReader(r)}
	parser.visit = func(path []string, p *jsonStream, w io.Writer) (bool, error) {
		field := strings.Join(path, ".")
		if mode == "output" {
			if field != "response_format" {
				return false, nil
			}
			var format bytes.Buffer
			if err := p.str(&format); err != nil {
				return true, err
			}
			if format.String() != `"url"` {
				return true, errors.New("response format is not url")
			}
			changed = true
			_, err := io.WriteString(w, `"b64_json"`)
			return true, err
		}
		var link string
		gemini := field == "contents.[].parts.[]"
		switch field {
		case "contents.[].parts.[]":
			var part bytes.Buffer
			if err := p.raw(path, &part, len(path)); err != nil {
				return true, err
			}
			var item struct{ FileData struct{ FileURI string } }
			if err := json.Unmarshal(part.Bytes(), &item); err != nil {
				return true, err
			}
			link = item.FileData.FileURI
			if link == "" {
				_, err := w.Write(part.Bytes())
				return true, err
			}
		case "image", "image.url", "image.image_url", "images.[]", "images.[].url", "images.[].image_url", "mask", "mask.url", "mask.image_url",
			"input_reference", "last_frame", "reference_images.[]", "reference_videos.[]", "reference_audios.[]", "videos.[]", "audios.[]":
			b, err := p.r.Peek(1)
			if err != nil || b[0] != '"' {
				return false, err
			}
			var raw bytes.Buffer
			if err := p.str(&raw); err != nil {
				return true, err
			}
			if err := json.Unmarshal(raw.Bytes(), &link); err != nil {
				return true, err
			}
		default:
			return false, nil
		}
		changed = true
		return true, refs.writeMedia(ctx, t.creativeClient, w, link, gemini)
	}
	// Finish reading every source before sending any bytes to the provider.
	// Persist the assembled JSON once so restart recovery uses the exact request.
	write := func(w io.Writer) error {
		if err := parser.value(nil, w, 0); err != nil {
			return err
		}
		if !changed {
			return errors.New("no compatible field")
		}
		return nil
	}
	if t.store.root == "" {
		var buf bytes.Buffer
		if err := write(&buf); err != nil {
			return err
		}
		task.Request.Body = buf.Bytes()
	} else {
		ref, err := t.store.savePayload(task.ID, "request", write)
		if err != nil {
			return err
		}
		ref.Raw = true
		task.RequestData = ref
	}
	task.Request.Creative = nil
	return nil
}

// Only the private callback receives provider details. Do not copy echoed
// request fields into the diagnostic or change the public task response.
func creativeFailureText(path string, body []byte) string {
	if len(body) > 64<<10 {
		return ""
	}
	var data any
	if json.Unmarshal(body, &data) != nil {
		text := strings.TrimSpace(string(body))
		if len(text) <= 1024 && !strings.ContainsAny(text, "{}[]<>") {
			return text
		}
		return ""
	}
	for _, field := range []string{path, "error.message", "message", "detail", "error", "error_message", "error.code"} {
		if field == "" {
			continue
		}
		v, _ := ResolvePath(data, field)
		if text, ok := v.(string); ok && text != "" {
			return text[:min(len(text), 4096)]
		}
	}
	return ""
}
