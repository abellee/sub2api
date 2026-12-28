package relay

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCreativeRejection(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{400, `{"error":{"message":"Invalid or unsupported file uri"}}`, "input"},
		{400, `{"error":{"message":"Unknown name 'fileData' at contents[0].parts[1]"}}`, "input"},
		{422, `{"detail":"只支持 Base64，不支持图片链接"}`, "input"},
		{415, "Only base64 image data is supported", "input"},
		{400, `{"error":{"code":"unsupported_image_url"}}`, "input"},
		{400, `{"error":{"param":"response_format","message":"Invalid value: 'url'. Supported values are: 'b64_json'."}}`, "output"},
		{422, "response_format=url is not supported", "output"},
		{400, `{"data":{"task_id":"accepted"},"error":"unsupported URL"}`, ""},
		{400, `{"request_id":"accepted","message":"URL not supported"}`, ""},
		{400, `{"error":{"message":"unsupported image format","param":"image_url"}}`, ""},
		{400, `{"error":{"message":"invalid parameter","input":"unsupported URL"}}`, ""},
		{400, "Invalid argument", ""}, {400, "Image URL expired", ""}, {400, "failed to fetch image URL", ""},
		{200, "unsupported URL", ""}, {408, "unsupported URL", ""}, {429, "unsupported URL", ""}, {503, "unsupported URL", ""},
	} {
		if got := creativeRejection(testSchema(), tc.status, []byte(tc.body)); got != tc.want {
			t.Errorf("%d %s: got %q want %q", tc.status, tc.body, got, tc.want)
		}
	}
}

type creativeFetch func(*http.Request) (*http.Response, error)

func (f creativeFetch) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCreativeURLFallback(t *testing.T) {
	const link = "https://cdn.example/a?sig=A%2BB&expires=42"
	const input = `{"error":{"message":"image URLs are not supported, only base64 images"}}`
	const output = `{"error":{"message":"response_format url is not supported"}}`
	const image = `{"images":[{"image_url":"` + link + `"}],"response_format":"url"}`
	const gemini = `{"contents":[{"parts":[{"text":"` + link + `"},{"fileData":{"fileUri":"` + link + `","mimeType":"image/png"}}]}]}`
	for _, tc := range []struct {
		name, body, reject, wantStatus, path, wantValue string
		creates, downloads                              int32
	}{
		{"url success", image, "", StatusSucceeded, "images.0.image_url", link, 1, 0},
		{"frames", `{"input_reference":"` + link + `","last_frame":"` + link + `"}`, input, StatusSucceeded, "last_frame", "data:image/png;base64,Y2F0", 2, 2},
		{"mapped", `{"images":[{"url":"` + link + `"}]}`, input, StatusSucceeded, "images.0.url", "data:image/png;base64,Y2F0", 2, 1},
		{"mask", `{"mask":{"image_url":"` + link + `"}}`, input, StatusSucceeded, "mask.image_url", "data:image/png;base64,Y2F0", 2, 1},
		{"unverified", `{"images":["https://other.example/file"]}`, input, StatusFailed, "images.0", "https://other.example/file", 1, 0},
		{"edit", image, input, StatusSucceeded, "images.0.image_url", "data:image/png;base64,Y2F0", 2, 1},
		{"gemini", gemini, input, StatusSucceeded, "contents.0.parts.1.inlineData.data", "Y2F0", 2, 1},
		{"output", image, output, StatusSucceeded, "response_format", "b64_json", 2, 0},
		{"text only", `{"prompt":"cat","response_format":"url"}`, output, StatusSucceeded, "response_format", "b64_json", 2, 0},
		{"second refusal", image, input, StatusFailed, "images.0.image_url", "data:image/png;base64,Y2F0", 2, 1},
		{"non creative", image, input, StatusFailed, "images.0.image_url", link, 1, 0},
		{"size changed", image, input, StatusFailed, "images.0.image_url", link, 1, 1},
		{"unrelated error", image, `{"error":"invalid image resolution"}`, StatusFailed, "images.0.image_url", link, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, err := NewDiskStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			registry := NewSchemaRegistry(nil)
			schema := testSchema()
			schema.Mode = "sync"
			schema.Request.BodyMode = "passthrough"
			schema.Request.StaticFields = nil
			schema.Request.FieldMap = nil
			schema.Request.IdempotencyHeader = "Idempotency-Key"
			if err := registry.Put(schema); err != nil {
				t.Fatal(err)
			}
			var creates, downloads atomic.Int32
			keys := make(chan string, 4)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count := creates.Add(1)
				if count > 3 {
					t.Error("retry loop")
					w.WriteHeader(400)
					return
				}
				keys <- r.Header.Get("Idempotency-Key")
				if r.Header.Get("X-Media-Creative-References") != "" || r.Header.Get("X-Media-Creative-Operation") != "" {
					t.Error("internal metadata forwarded")
				}
				var fields map[string]any
				raw, err := io.ReadAll(r.Body)
				if err != nil || int64(len(raw)) != r.ContentLength || json.Unmarshal(raw, &fields) != nil {
					t.Errorf("bad upstream body %s", raw)
				}
				if count == 1 && (strings.Contains(string(raw), "base64,") || strings.Contains(string(raw), "inlineData")) {
					t.Error("encoded before rejection")
				}
				if count == tc.creates {
					if got, _ := ResolvePath(fields, tc.path); got != tc.wantValue {
						t.Errorf("%s in %s", tc.path, raw)
					}
					if tc.name == "gemini" {
						if prompt, _ := ResolvePath(fields, "contents.0.parts.0.text"); prompt != link || strings.Contains(string(raw), "fileData") {
							t.Errorf("changed prompt or retained fileData: %s", raw)
						}
					}
					if tc.name == "output" {
						if got, _ := ResolvePath(fields, "images.0.image_url"); got != link {
							t.Error("output retry changed input")
						}
					}
				}
				if tc.reject != "" && (count == 1 || tc.name == "second refusal") {
					w.WriteHeader(400)
					io.WriteString(w, tc.reject)
					return
				}
				io.WriteString(w, `{"data":{"result":{"data":{"image_urls":["https://example.test/output"]}}}}`)
			}))
			defer upstream.Close()
			tracker := NewTracker(store, registry.Get, upstream.Client(), nil)
			defer tracker.Stop()
			tracker.creativeClient.Transport = creativeFetch(func(req *http.Request) (*http.Response, error) {
				downloads.Add(1)
				if req.URL.String() != link || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
					t.Error("incorrect media fetch")
				}
				content := "cat"
				if tc.name == "size changed" {
					content += "s"
				}
				return &http.Response{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(strings.NewReader(content))}, nil
			})
			mux := http.NewServeMux()
			NewRelayHandler(registry, store, tracker, relaySecret, nil).Register(mux)
			headers := map[string]string{HeaderUpstreamURL: upstream.URL, HeaderIdempotencyKey: "operation-2", HeaderUserID: "2", "Content-Type": "application/json"}
			if tc.name != "non creative" {
				headers["X-Media-Creative-Operation"] = "operation-02"
				hash := sha256.Sum256([]byte(link))
				headers["X-Media-Creative-References"] = fmt.Sprintf(`{"%x":{"mime":"image/png","size":3}}`, hash[:16])
				if tc.name == "text only" {
					headers["X-Media-Creative-References"] = "{}"
				}
			}
			submit := func() string {
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, signedRequest(t, "POST", "/relay/"+schema.ID+"/x", []byte(tc.body), headers))
				var out struct {
					ID string `json:"task_id"`
				}
				if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.ID == "" {
					t.Fatal(w.Code, w.Body.String())
				}
				return out.ID
			}
			id := submit()
			saved := awaitTask(t, store, id, func(task *Task) bool {
				return task.Status == StatusSucceeded || task.Status == StatusFailed || task.Status == StatusRecoveryRequired
			})
			if saved.Status != tc.wantStatus || creates.Load() != tc.creates || downloads.Load() != tc.downloads || saved.RequestData != nil || submit() != id {
				t.Fatalf("status %s, creates %d, downloads %d: %s", saved.Status, creates.Load(), downloads.Load(), saved.PrivateCause)
			}
			// Failed tasks can drop the response before a delayed callback.
			saved.Response, saved.ResponseSummary = nil, nil
			raw, err := BuildCallbackPayload(saved)
			var cb map[string]any
			if err != nil || json.Unmarshal(raw, &cb) != nil {
				t.Fatal(err)
			}
			if tc.name == "non creative" {
				if cb["creative_operation"] != nil || cb["creative_lookup"] != nil {
					t.Fatal(string(raw))
				}
			} else if cb["creative_operation"] != "operation-02" || cb["creative_lookup"] != saved.IdempotencyKey || saved.IdempotencyKey == "" {
				t.Fatal(string(raw))
			}
			if tc.wantStatus == StatusFailed && tc.name != "non creative" {
				if cb["response_status"] != float64(400) {
					t.Fatal(string(raw))
				}
				if tc.name == "second refusal" && cb["error_message"] != "image URLs are not supported, only base64 images" {
					t.Fatal(string(raw))
				}
			} else if cb["response_status"] != nil {
				t.Fatal(string(raw))
			}
			for range tc.creates {
				if key := <-keys; key != id {
					t.Errorf("idempotency key %q, want %q", key, id)
				}
			}
		})
	}
}

func TestCreativeFallbackPrivateAddress(t *testing.T) {
	c := newCreativeClient()
	for _, url := range []string{"https://127.0.0.1/a", "https://[::1]/a", "https://169.254.169.254/a", "https://100.64.0.1/a"} {
		req, _ := http.NewRequestWithContext(context.Background(), "GET", url, nil)
		if _, err := c.Do(req); err == nil || !strings.Contains(err.Error(), "non-public creative reference") {
			t.Fatalf("%s: %v", url, err)
		}
	}
}

func TestCreativeFailureText(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"failure":{"why":"custom"},"message":"other","prompt":"private"}`, "custom"},
		{`{"error":{"message":"invalid image","input":"private"}}`, "invalid image"},
		{`{"prompt":"private"}`, ""},
		{`{"message":"truncated`, ""},
		{"unsupported image format", "unsupported image format"},
	} {
		if got := creativeFailureText("failure.why", []byte(tc.body)); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}
