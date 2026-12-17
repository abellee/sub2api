package relay

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGeminiInteractionsMediaLifecycle(t *testing.T) {
	for _, mode := range []string{"sync", "stream", "background", "empty"} {
		t.Run(mode, func(t *testing.T) {
			image := map[string]any{"type": "image", "mime_type": "image/png", "data": base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nimage"))}
			response := map[string]any{"id": "int_provider", "object": "interaction", "status": "completed", "model": "gemini-nano-banana-3", "usage": map[string]any{"total_input_tokens": 20, "total_output_tokens": 2240}, "steps": []any{map[string]any{"type": "thought", "content": []any{image}}, map[string]any{"type": "model_output", "content": []any{map[string]any{"type": "text", "text": "generated two images"}, image, image}}}}
			if mode == "empty" {
				response["steps"] = []any{map[string]any{"type": "model_output", "content": []any{map[string]any{"type": "text", "text": "no image"}}}}
			}
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Goog-Api-Key") != "supplier-key" || r.Header.Get("Api-Revision") != "2026-05-20" {
					t.Error("upstream authentication or revision missing")
				}
				if r.Method == http.MethodGet {
					if r.URL.Path != "/v1beta/interactions/int_provider" {
						t.Error("incorrect background query", r.URL.Path)
					}
					_ = json.NewEncoder(w).Encode(response)
					return
				}
				calls++
				if r.URL.Path != "/v1beta/interactions" {
					t.Error("incorrect upstream endpoint", r.URL.Path)
				}
				raw, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(raw), `"model":"gemini-nano-banana-3-2k"`) {
					t.Error("missing upstream size variant")
				}
				if !strings.Contains(string(raw), `"future_field":9007199254740993`) || !strings.Contains(string(raw), `"background":"transparent"`) || !strings.Contains(string(raw), `"previous_interaction_id":"int_previous"`) {
					t.Error("request parameters changed", string(raw))
				}
				if mode == "background" {
					_, _ = io.WriteString(w, `{"id":"int_provider","status":"in_progress"}`)
					return
				}
				if mode == "stream" {
					if !strings.Contains(string(raw), `"stream":true`) {
						t.Error("stream parameter was not forwarded")
					}
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, "event: interaction.created\ndata: {\"event_type\":\"interaction.created\",\"interaction\":{\"id\":\"int_provider\",\"model\":\"gemini-nano-banana-3\"}}\n\nevent: step.start\ndata: {\"event_type\":\"step.start\",\"index\":0,\"step\":{\"type\":\"model_output\"}}\n\n")
					for i := 0; i < 2; i++ {
						raw, _ := json.Marshal(map[string]any{"event_type": "step.delta", "event_id": fmt.Sprintf("image_%d", i), "index": 0, "delta": image})
						_, _ = fmt.Fprintf(w, "event: step.delta\ndata: %s\n\n", raw)
					}
					final := make(map[string]any)
					for k, v := range response {
						if k != "steps" {
							final[k] = v
						}
					}
					raw, _ := json.Marshal(map[string]any{"event_type": "interaction.completed", "interaction": final})
					_, _ = fmt.Fprintf(w, "event: interaction.completed\ndata: %s\n\n", raw)
					return
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer upstream.Close()
			callbacks := make(chan map[string]any, 1)
			callback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				callbacks <- body
				w.WriteHeader(http.StatusOK)
			}))
			defer callback.Close()
			registry := NewSchemaRegistry(nil)
			base := &Schema{ID: "existing-gemini", Version: 1, Mode: "sync", Upstream: UpstreamSpec{Create: CallSpec{Method: "POST", Path: "/v1beta/models/{model}:generateContent"}}, Request: RequestSpec{BodyMode: "passthrough"}, Response: ResponseSpec{Usage: UsageSpec{Quantity: 1, Unit: UnitImage}}}
			if err := registry.Put(base); err != nil {
				t.Fatal(err)
			}
			store, err := NewDiskStore(filepath.Join(t.TempDir(), "tasks"))
			if err != nil {
				t.Fatal(err)
			}
			tracker := NewTracker(store, registry.Get, nil, nil)
			defer tracker.Stop()
			tracker.ConfigureFiles(t.TempDir(), 1<<20)
			tracker.ConfigureDownloads("https://d.tokenfree.dev")
			if err := tracker.SetCallback(CallbackConfig{URL: callback.URL, Enabled: true, Secret: "cb"}); err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			handler := NewRelayHandler(registry, store, tracker, relaySecret, nil)
			handler.Register(mux)
			body := []byte(fmt.Sprintf(`{"model":"gemini-nano-banana-3","input":"two red circles","response_format":{"type":"image","image_size":"2K","background":"transparent"},"stream":%t,"background":%t,"previous_interaction_id":"int_previous","future_field":9007199254740993}`, mode == "stream", mode == "background"))
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, signedRequest(t, "POST", "/relay/existing-gemini", body, map[string]string{HeaderProtocol: "gemini_interactions", HeaderUpstreamURL: upstream.URL, HeaderCredential: "supplier-key", HeaderModel: "gemini-nano-banana-3-2k", HeaderRequestedModel: "gemini-nano-banana-3", "Content-Type": "application/json"}))
			if w.Code != 202 {
				t.Fatal(w.Code, w.Body.String())
			}
			var accepted map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &accepted)
			id := accepted["task_id"].(string)
			select {
			case cb := <-callbacks:
				if cb["model"] != "gemini-nano-banana-3" {
					t.Fatal("billing model changed", cb["model"])
				}
				if cb["parameters"].(map[string]any)["size"] != "2K" {
					t.Fatal("wrong billing size", cb["parameters"])
				}
				if mode == "empty" {
					if cb["status"] != "failed" || cb["usage"] != nil {
						t.Fatal("empty output must not be billed", cb)
					}
					return
				}
				if cb["usage"].(map[string]any)["quantity"] != float64(2) || len(cb["files"].([]any)) != 2 {
					t.Fatal("incorrect image count", cb["usage"])
				}
				if strings.Contains(string(mustJSON(cb)), image["data"].(string)) {
					t.Fatal("callback must not carry image bytes")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("missing billing callback")
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				task, _ := store.Get(id)
				if task.CallbackState == CallbackConfirmed {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("settlement not confirmed")
				}
				time.Sleep(time.Millisecond)
			}
			for _, format := range []string{"gemini_interactions", "gemini_interactions_sse"} {
				w = httptest.NewRecorder()
				target := "/relay/tasks/" + id + "?response_format=" + format
				mux.ServeHTTP(w, signedRequest(t, "GET", target, nil, nil))
				if w.Code != 200 || !strings.Contains(w.Body.String(), image["data"].(string)) {
					t.Fatal("image missing from interaction response", w.Code, w.Body.String())
				}
				if format == "gemini_interactions_sse" {
					if !strings.Contains(w.Body.String(), "event: interaction.completed") || !strings.Contains(w.Body.String(), "event: step.delta") {
						t.Fatal("invalid official event format")
					}
				} else {
					var got map[string]any
					if json.Unmarshal(w.Body.Bytes(), &got) != nil || got["id"] != "int_provider" || got["usage"] == nil {
						t.Fatal("official interaction fields missing")
					}
				}
			}
			if calls != 1 {
				t.Fatal("task was generated more than once", calls)
			}
			stored, _ := registry.Get(base.ID)
			if stored.Upstream.Create.Path != base.Upstream.Create.Path || stored.Mode != "sync" {
				t.Fatal("shared schema was changed")
			}
		})
	}
}

func TestCollectInteractionSSE_RejectsIncompleteStream(t *testing.T) {
	if _, err := collectInteractionSSE([]byte("event: step.delta\ndata: {\"event_type\":\"step.delta\",\"delta\":{\"type\":\"image\",\"data\":\"partial\"}}\n\n")); err == nil {
		t.Fatal("missing terminal event accepted")
	}
}
