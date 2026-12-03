package relay

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mediad/internal/config"
)

func TestPublicMediaResultsOnlyExposeSavedDownloads(t *testing.T) {
	const first = "https://pub-fixture.r2.dev/first.png?secret=one"
	const second = "https://i.picgo.si/second.png?secret=two"
	const unknown = "https://other-provider.invalid/unmapped.png"
	for _, format := range []string{"openai_url", "openai_b64_json", "openai_sse", "openai_edit_sse", "gemini", "grok_video", "task", "public", "accepted", "state", "failed", "expired"} {
		t.Run(format, func(t *testing.T) {
			store := NewMemoryStore(nil)
			tracker := NewTracker(store, nil, nil, nil)
			defer tracker.Stop()
			root := t.TempDir()
			tracker.ConfigureFiles(root, 1<<20)
			tracker.ConfigureDownloads("https://d.tokenfree.dev")
			if format == "accepted" {
				tracker.ConfigureDownloads("https://old-media.invalid")
				settings, err := config.OpenSettings(filepath.Join(root, "settings.json"), config.Config{PersistCredentials: true, DownloadBaseURL: "https://d.tokenfree.dev"})
				if err != nil {
					t.Fatal(err)
				}
				tracker.runtimeSettings = settings
			}
			h := NewRelayHandler(nil, store, tracker, relaySecret, nil)
			stream := format == "openai_b64_json" || format == "openai_sse" || format == "openai_edit_sse"
			task := &Task{ID: "mtask_public_urls", UserID: "2", KeyID: "2", Status: StatusSucceeded,
				CallbackState: CallbackConfirmed, CreatedAt: time.Now(), DownloadToken: "fixture-token"}
			if err := os.MkdirAll(filepath.Join(root, task.ID), 0700); err != nil {
				t.Fatal(err)
			}
			for i, source := range []string{first, second} {
				id := []string{"f0000", "f0001"}[i]
				task.Files = append(task.Files, ResultFile{ID: id, ContentType: "image/png", Remote: !stream,
					DownloadURL: "https://old-media.invalid/downloads/" + task.ID + "/" + id + "?token=fixture"})
				if err := WriteState(filepath.Join(root, task.ID, id+".remote"), remoteFile{URL: source, Header: http.Header{"Authorization": {"Bearer private"}}}); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, task.ID, id), []byte("image"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			metadata := map[string]any{
				"data":       []any{map[string]any{"url": first, "image_url": first, "revised_prompt": "revised image " + unknown}, map[string]any{"url": second, "download_url": second}},
				"image_urls": []any{first, second, unknown, "//other-provider.invalid/unmapped.png"},
				"result":     map[string]any{"nested": []any{map[string]any{"image_url": second, "text": "![image](" + first + ") " + unknown}}},
				"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
					map[string]any{"text": "Generated image " + first},
					map[string]any{"fileData": map[string]any{"mimeType": "image/png", "fileUri": first}, "thoughtSignature": "opaque//signature/+="},
					map[string]any{"fileData": map[string]any{"mimeType": "image/png", "fileUri": second}},
				}}, "finishReason": "STOP"}},
				"usage": map[string]any{"total_tokens": 7}, "usageMetadata": map[string]any{"totalTokenCount": 7},
			}
			task.ResponseSummary, _ = json.Marshal(metadata)
			task.Result = map[string]any{"image_urls": []any{first, second, unknown}}
			if format == "failed" || format == "state" || format == "expired" {
				task.Status, task.ErrorMessage = StatusFailed, "File unavailable at "+first+" or "+unknown
				task.ResponseStatus = 502
				task.Response = []byte(`{"error":{"message":"failed at ` + unknown + `"},"url":"` + first + `"}`)
			}
			if format == "expired" {
				task.ErrorCode = "result_staging_failed"
			}
			if err := store.Create(task); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			mux := http.NewServeMux()
			h.Register(mux)
			switch format {
			case "task":
				r := signedRequest(t, "GET", "/relay/tasks/"+task.ID, nil, map[string]string{HeaderUserID: "2", HeaderKeyID: "2"})
				mux.ServeHTTP(w, r)
			case "public":
				mux.ServeHTTP(w, httptest.NewRequest("GET", "/downloads/"+task.ID+"/result?token="+h.resultToken(task.ID), nil))
			case "accepted":
				h.writeAccepted(w, task, false)
			default:
				if stream {
					h.waitStandardResult(w, httptest.NewRequest("GET", "/", nil), task, format)
				} else {
					resultFormat := format
					if format == "failed" || format == "expired" {
						resultFormat = "openai_url"
					}
					h.handleStandardResult(w, httptest.NewRequest("GET", "/", nil), task, resultFormat)
				}
			}
			wantStatus := http.StatusOK
			if format == "accepted" {
				wantStatus = http.StatusAccepted
			}
			if format == "failed" {
				wantStatus = http.StatusBadGateway
			}
			if format == "expired" {
				wantStatus = http.StatusGone
			}
			if w.Code != wantStatus {
				t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
			}
			body := w.Body.String()
			for _, forbidden := range []string{"r2.dev", "picgo.si", "other-provider.invalid", "old-media.invalid", "Bearer private"} {
				if strings.Contains(body, forbidden) {
					t.Fatalf("%s leaked: %s", forbidden, body)
				}
			}
			if !strings.Contains(body, "https://d.tokenfree.dev/") && format != "state" && format != "expired" {
				t.Fatalf("missing public link: %s", body)
			}
			if stream && !strings.Contains(body, base64.StdEncoding.EncodeToString([]byte("image"))) {
				t.Fatal("image body lost")
			}
			if format == "gemini" && (!strings.Contains(body, "opaque//signature/+=") || !strings.Contains(body, "Generated image") || !strings.Contains(body, `"totalTokenCount":7`)) {
				t.Fatal("Gemini metadata changed")
			}
			if format == "openai_url" || format == "gemini" {
				var got map[string]any
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				urls := got["image_urls"].([]any)
				if !strings.Contains(urls[0].(string), "/f0000.png?") || !strings.Contains(urls[1].(string), "/f0001.png?") {
					t.Fatal("file aliases mapped to the wrong file", urls)
				}
			}
			mapping, err := os.ReadFile(filepath.Join(root, task.ID, "f0000.remote"))
			if err != nil || !bytes.Contains(mapping, []byte(first)) || !bytes.Contains(mapping, []byte("Bearer private")) {
				t.Fatal("private source mapping changed")
			}
			saved, _ := store.Get(task.ID)
			if !bytes.Contains(saved.ResponseSummary, []byte(first)) {
				t.Fatal("private upstream response changed")
			}
		})
	}
}

func TestPublicMediaResultsRemoveURLsWhenMappingIsUnavailable(t *testing.T) {
	h := &RelayHandler{}
	task := &Task{ID: "mtask_missing", Files: []ResultFile{{ID: "f0000", Remote: true, ContentType: "image/png", DownloadURL: "https://d.tokenfree.dev/downloads/mtask_missing/f0000?token=fixture"}}}
	value := map[string]any{"nested": []any{map[string]any{"url": "https://i.picgo.si/image.png", "text": "![image](https://pub-fixture.r2.dev/image.png)"}}, "https://provider.invalid/key": "value",
		"thoughtSignature": "//opaque/base64/+==", "thought_signature": "https://i.picgo.si/not-a-signature", "b64_json": map[string]any{"url": "https://provider.invalid/not-base64"}}
	raw, _ := json.Marshal(h.publicResult(task, value))
	if strings.Contains(string(raw), "picgo.si") || strings.Contains(string(raw), "r2.dev") || strings.Contains(string(raw), "provider.invalid") {
		t.Fatalf("unmapped address leaked: %s", raw)
	}
	if !strings.Contains(string(raw), "//opaque/base64/+==") {
		t.Fatal("base64 signature changed")
	}
}
