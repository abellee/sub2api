package relay

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVideoContentEndToEnd(t *testing.T) {
	for _, mode := range []string{"seconds", "duration_seconds", "duration", "text_duration", "existing_url", "unauthorized", "json_content"} {
		t.Run(mode, func(t *testing.T) {
			var creates, contentRequests, callbacks atomic.Int32
			movie := "\x00\x00\x00\x18ftypisom-test-video"
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer sk-upstream-key" {
					t.Error("missing upstream credential")
				}
				switch r.URL.Path {
				case "/v1/videos":
					if r.Method != http.MethodPost {
						t.Error("generation must only use POST")
					}
					creates.Add(1)
					io.WriteString(w, `{"id":"up-video","status":"queued"}`)
				case "/v1/videos/up-video":
					if mode == "existing_url" {
						io.WriteString(w, `{"status":"completed","video":{"url":"/existing.mp4","duration":"3"}}`)
					} else {
						io.WriteString(w, `{"status":"completed","progress":100}`)
					}
				case "/v1/videos/up-video/content", "/existing.mp4":
					if r.URL.Path != "/existing.mp4" {
						contentRequests.Add(1)
						if mode == "existing_url" {
							t.Error("content fallback replaced an existing result URL")
						}
					}
					if mode == "unauthorized" {
						w.WriteHeader(401)
						return
					}
					if mode == "json_content" {
						w.Header().Set("Content-Type", "application/json")
						io.WriteString(w, `{"error":"not ready"}`)
						return
					}
					// H3's content endpoint may not implement HEAD.
					if r.Method == http.MethodHead {
						w.WriteHeader(405)
						return
					}
					w.Header().Set("Content-Type", "video/mp4")
					http.ServeContent(w, r, "video.mp4", time.Time{}, strings.NewReader(movie))
				default:
					t.Error("unexpected upstream path", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer up.Close()
			failed := mode == "unauthorized" || mode == "json_content"
			callback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				var event struct {
					Status string `json:"status"`
					Model  string `json:"model"`
					Usage  *Usage `json:"usage"`
				}
				if err := json.Unmarshal(body, &event); err != nil {
					t.Error(err)
				}
				if bytes.Contains(body, []byte(up.URL)) || bytes.Contains(body, []byte("sk-upstream-key")) {
					t.Error("upstream credentials or URL leaked to callback")
				}
				want := float64(2)
				if mode == "existing_url" {
					want = 3
				}
				if failed {
					if event.Status != StatusFailed || event.Usage != nil {
						t.Error("failed download billed successful usage")
					}
				} else if event.Status != StatusSucceeded || event.Model != "h3-base-extrafast-768p" || event.Usage == nil || event.Usage.Quantity != want || event.Usage.Unit != UnitSecond {
					t.Errorf("wrong video settlement: %+v", event)
				}
				callbacks.Add(1)
				w.WriteHeader(200)
			}))
			defer callback.Close()
			root := t.TempDir()
			store, err := NewDiskStore(filepath.Join(root, "tasks"))
			if err != nil {
				t.Fatal(err)
			}
			if mode == "duration_seconds" {
				store = NewMemoryStore(nil)
			}
			schema := &Schema{ID: "video-content", Version: 1, Mode: "async",
				Upstream:   UpstreamSpec{Create: CallSpec{Method: "POST", Path: "/v1/videos"}, Query: &CallSpec{Method: "GET", Path: "/v1/videos/{task_id}"}},
				Request:    RequestSpec{BodyMode: "passthrough", Credential: map[string]string{"Authorization": "Bearer {credential}"}},
				Response:   ResponseSpec{TaskID: "id", Status: "status", Result: map[string]string{"files": "video.url", "video_url": "url"}, Usage: UsageSpec{Quantity: "video.duration", Unit: UnitSecond, FallbackParameter: "duration"}},
				TaskStates: TaskStatesSpec{Success: []string{"completed"}, Failure: []string{"failed"}}}
			registry := NewSchemaRegistry(nil)
			if err := registry.Put(schema); err != nil {
				t.Fatal(err)
			}
			tracker := NewTracker(store, registry.Get, nil, nil)
			defer tracker.Stop()
			tracker.ConfigureFiles(filepath.Join(root, "media"), 1024)
			tracker.ConfigureDownloads("https://d.example")
			tracker.downloadAttempts = 1
			if err := tracker.SetCallback(CallbackConfig{URL: callback.URL, Secret: "callback", Enabled: true}); err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			NewRelayHandler(registry, store, tracker, relaySecret, nil).Register(mux)
			field := "seconds"
			if mode == "duration" || mode == "duration_seconds" {
				field = mode
			}
			var duration any = float64(2)
			if mode == "text_duration" {
				field, duration = "duration", "2"
			}
			body, _ := json.Marshal(map[string]any{"model": "h3-base-extrafast-768p", "prompt": "a red ball", field: duration})
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, signedRequest(t, "POST", "/relay/video-content/v1/videos", body, map[string]string{HeaderUpstreamURL: up.URL, HeaderModel: "h3-base-upstream", HeaderRequestedModel: "h3-base-extrafast-768p", HeaderUserID: "2", HeaderProtocol: "grok_video", "Content-Type": "application/json"}))
			if w.Code != 202 {
				t.Fatal(w.Code, w.Body.String())
			}
			var accepted struct {
				TaskID string `json:"task_id"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &accepted); err != nil {
				t.Fatal(err)
			}
			task := awaitTask(t, store, accepted.TaskID, func(task *Task) bool { return task.CallbackState == CallbackConfirmed })
			if creates.Load() != 1 || callbacks.Load() != 1 {
				t.Fatal("task resubmitted or settled twice", creates.Load(), callbacks.Load())
			}
			if failed {
				if task.Status != StatusFailed || task.ErrorCode != "result_staging_failed" || task.Usage != nil || len(task.Files) != 0 {
					t.Fatal("invalid content delivered", task.Status, task.ErrorCode)
				}
				return
			}
			if task.Status != StatusSucceeded || len(task.Files) != 1 || !task.Files[0].Remote || task.Files[0].ContentType != "video/mp4" || task.Parameters["duration"] != duration {
				t.Fatal("video was not staged", task)
			}
			wantSource := "request"
			if mode == "existing_url" {
				wantSource = "upstream"
			}
			if task.DurationSource != wantSource {
				t.Fatalf("duration source = %q, want %q", task.DurationSource, wantSource)
			}
			if mode == "existing_url" && contentRequests.Load() != 0 {
				t.Fatal("unexpected content fallback")
			}
			if _, err := os.Stat(filepath.Join(root, "media", task.ID, "f0000")); !os.IsNotExist(err) {
				t.Fatal("video body was copied to disk", err)
			}
			if mode == "seconds" {
				tracker.Stop()
				store, err = NewDiskStore(filepath.Join(root, "tasks"))
				if err != nil {
					t.Fatal(err)
				}
				tracker = NewTracker(store, registry.Get, nil, nil)
				defer tracker.Stop()
				tracker.ConfigureFiles(filepath.Join(root, "media"), 1024)
				mux = http.NewServeMux()
				NewRelayHandler(registry, store, tracker, relaySecret, nil).Register(mux)
			}
			u, _ := url.Parse(task.Files[0].DownloadURL)
			req := httptest.NewRequest("GET", u.RequestURI(), nil)
			req.Header.Set("Range", "bytes=0-7")
			req.Header.Set("Authorization", "Bearer client-key")
			w = httptest.NewRecorder()
			mux.ServeHTTP(w, req)
			if w.Code != 206 || w.Body.String() != movie[:8] {
				t.Fatal("video range download failed", w.Code, w.Body.String())
			}
			if creates.Load() != 1 {
				t.Fatal("download resubmitted generation")
			}
		})
	}
}

func TestVideoContentFallbackScope(t *testing.T) {
	schema := &Schema{Mode: "async", Upstream: UpstreamSpec{Create: CallSpec{Path: "/v1/videos"}, Query: &CallSpec{Path: "/v1/videos/{task_id}"}}}
	for _, mode := range []string{"other_api", "sync", "no_query", "no_task"} {
		t.Run(mode, func(t *testing.T) {
			copy := *schema
			task := &Task{ID: "task", Schema: &copy, UpstreamURL: "http://unused.invalid", UpstreamTaskID: "up-video"}
			switch mode {
			case "other_api":
				copy.Upstream.Create.Path = "/generate"
			case "sync":
				copy.Mode = "sync"
			case "no_query":
				copy.Upstream.Query = nil
			case "no_task":
				task.UpstreamTaskID = ""
			}
			if _, err := (&ResultStager{Root: t.TempDir()}).Stage(t.Context(), task); err == nil || !strings.Contains(err.Error(), "no result files") {
				t.Fatal("non-video task used content fallback", err)
			}
		})
	}
}
