package relay

import (
	"encoding/json"
	"fmt"
	"mediad/internal/config"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func upstreamLinksFixture(t *testing.T) (*Tracker, *ManagementHandler, *http.ServeMux) {
	t.Helper()
	root := t.TempDir()
	settings, err := config.OpenSettings(filepath.Join(root, "settings.json"), config.Config{DataDir: root, PersistCredentials: true})
	if err != nil {
		t.Fatal(err)
	}
	tracker := NewTracker(NewMemoryStore(nil), nil, nil, nil)
	t.Cleanup(tracker.Stop)
	tracker.ConfigureFiles(filepath.Join(root, "media"), 1024)
	tracker.store.upstream, err = openUpstreamIndex(tracker.stager.Root)
	if err != nil {
		t.Fatal(err)
	}
	tracker.ConfigureDownloads("https://media.example")
	h := NewManagementHandler(nil, tracker.store, tracker, "admin")
	h.Settings = settings
	mux := http.NewServeMux()
	h.Register(mux)
	return tracker, h, mux
}

func upstreamLinksRequest(mux *http.ServeMux, method, path, body, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/management"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestUpstreamLinksGroupingPaginationAndWhitelist(t *testing.T) {
	tracker, h, mux := upstreamLinksFixture(t)
	for i := range 23 {
		domain := fmt.Sprintf("node%d.cdn.example.com", i)
		if i == 22 {
			domain = "other.example.net"
		}
		path := filepath.Join(tracker.stager.Root, fmt.Sprintf("mtask_%02d", i), "f0000.remote")
		if err := WriteState(path, remoteFile{URL: fmt.Sprintf("https://%s/image/%d?signature=original%%2Fvalue", domain, i), Header: http.Header{"Authorization": {"private-key"}}}); err != nil {
			t.Fatal(err)
		}
		at := time.Unix(1700000000+int64(i), 0)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := tracker.store.upstream.backfill(t.Context(), tracker.stager.Root); err != nil {
		t.Fatal(err)
	}
	if w := upstreamLinksRequest(mux, "GET", "/upstream-links", "", ""); w.Code != 401 {
		t.Fatal("unprotected originals", w.Code)
	}
	get := func(query string) struct {
		Domains []upstreamDomain `json:"domains"`
		Links   []upstreamLink   `json:"links"`
		Total   int              `json:"total"`
	} {
		w := upstreamLinksRequest(mux, "GET", "/upstream-links"+query, "", "admin")
		if w.Code != 200 || strings.Contains(w.Body.String(), "private-key") || strings.Contains(w.Body.String(), "Authorization") {
			t.Fatal("catalog failed or credential header exposed", w.Code, w.Body.String())
		}
		var out struct {
			Domains []upstreamDomain `json:"domains"`
			Links   []upstreamLink   `json:"links"`
			Total   int              `json:"total"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	overview := get("")
	if len(overview.Domains) != 2 || len(overview.Links) != 0 || overview.Total != 0 {
		t.Fatal("overview should only load domains", overview)
	}
	latest := get("?domain=cdn.example.com")
	if latest.Total != 22 || len(latest.Links) != 10 || latest.Links[0].TaskID != "mtask_21" || latest.Links[9].TaskID != "mtask_12" {
		t.Fatal("domain should default to the latest ten links", latest)
	}
	first := get("?domain=cdn.example.com&page=1&page_size=20")
	if first.Total != 22 || len(first.Links) != 20 || len(first.Domains) != 2 || first.Domains[0].Domain != "example.com" || first.Domains[0].Count != 22 || first.Links[0].TaskID != "mtask_21" || !strings.Contains(first.Links[0].URL, "signature=original%2Fvalue") {
		t.Fatal("wrong grouping or pagination", first)
	}
	second := get("?domain=cdn.example.com&page=2&page_size=20")
	if len(second.Links) != 2 || second.Links[0].TaskID != "mtask_01" {
		t.Fatal("wrong second page", second)
	}
	if len(get("?domain=cdn.example.com&page=99").Links) != 0 {
		t.Fatal("page beyond end")
	}
	for _, query := range []string{"?page=0", "?page_size=101", "?page=abc", "?domain=https://bad.example"} {
		if w := upstreamLinksRequest(mux, "GET", "/upstream-links"+query, "", "admin"); w.Code != 400 {
			t.Fatal(query, w.Code)
		}
	}
	for _, domain := range []string{" CDN.Example.com. ", "cdn.example.com", "empty.example.org"} {
		w := upstreamLinksRequest(mux, "PUT", "/upstream-links/whitelist", fmt.Sprintf(`{"domain":%q,"allowed":true}`, domain), "admin")
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if len(h.Settings.Active().UpstreamLinkWhitelist) != 2 {
		t.Fatal("not normalized/deduplicated")
	}
	for raw, want := range map[string]bool{"https://new.random.example.com/image": true, "https://example.com/image": true, "https://example.com.evil.org/image": false, "https://notexample.com/image": false} {
		if got := tracker.directUpstreamURL(remoteFile{URL: raw}); got != want {
			t.Fatalf("%s: direct=%v, want %v", raw, got, want)
		}
	}
	if tracker.directUpstreamURL(remoteFile{URL: "https://example.com/v1/videos/task/content", Header: http.Header{"Authorization": {"Bearer private"}}}) {
		t.Fatal("authenticated content must stay behind the media proxy")
	}
	groups := get("").Domains
	if len(groups) != 3 || !groups[0].Whitelisted {
		t.Fatal(groups)
	}
	for _, body := range []string{`{"domain":"*.example.com","allowed":true}`, `{"domain":"cdn.example.com"}`, `{"domain":"cdn.example.com/path","allowed":true}`} {
		if w := upstreamLinksRequest(mux, "PUT", "/upstream-links/whitelist", body, "admin"); w.Code != 400 {
			t.Fatal(body, w.Code)
		}
	}
	w := upstreamLinksRequest(mux, "PUT", "/upstream-links/whitelist", `{"domain":"cdn.example.com","allowed":false}`, "admin")
	if w.Code != 200 || get("").Domains[0].Whitelisted {
		t.Fatal("removal failed")
	}
	restarted, err := config.OpenSettings(filepath.Join(h.Settings.Active().DataDir, "settings.json"), config.Config{})
	if err != nil || len(restarted.Active().UpstreamLinkWhitelist) != 1 || restarted.Active().UpstreamLinkWhitelist[0] != "example.org" {
		t.Fatal("whitelist did not survive restart", err)
	}
}

func TestUpstreamWhitelistPreservesOriginalURLsAcrossResultFormats(t *testing.T) {
	tracker, management, mux := upstreamLinksFixture(t)
	task := &Task{ID: "mtask_direct", UserID: "2", KeyID: "7", Status: StatusSucceeded, CallbackState: CallbackConfirmed, CreatedAt: time.Now(), UpstreamURL: "https://provider.example", Files: []ResultFile{{ID: "f0000", Remote: true, ContentType: "image/png"}, {ID: "f0001", Remote: true, ContentType: "video/mp4"}, {ID: "f0002", ContentType: "image/png"}}}
	urls := []string{"https://cdn.example.com/f0000?X-Amz-Signature=keep%2Fexact&x=1", "https://sub.cdn.example.com/video.mp4?signature=keep"}
	for i, raw := range urls {
		if err := WriteState(filepath.Join(tracker.stager.Root, task.ID, task.Files[i].ID+".remote"), remoteFile{URL: raw}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tracker.store.Create(task); err != nil {
		t.Fatal(err)
	}
	if err := tracker.prepareDownloadLinks(task); err != nil {
		t.Fatal(err)
	}
	proxy := task.Files[0].DownloadURL
	h := NewRelayHandler(nil, tracker.store, tracker, "relay", nil)
	render := func(raw string) string {
		value := h.publicResult(task, map[string]any{"data": []any{map[string]any{"url": raw}}, "candidates": []any{map[string]any{"fileUri": raw}}, "video": map[string]any{"url": raw}, "files": task.Files})
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if strings.Contains(render(urls[0]), "cdn.example.com") {
		t.Fatal("non-whitelisted URL exposed")
	}
	if w := upstreamLinksRequest(mux, "PUT", "/upstream-links/whitelist", `{"domain":"cdn.example.com","allowed":true}`, "admin"); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if !strings.Contains(render(proxy), "X-Amz-Signature=keep%2Fexact") {
		t.Fatal("existing proxy response not updated")
	}
	if err := tracker.prepareDownloadLinks(task); err != nil {
		t.Fatal(err)
	}
	if !task.Files[0].Direct || formattedDownloadURL(task.Files[0]) != urls[0] || !task.Files[1].Direct || task.Files[2].Direct {
		t.Fatal("main domain or inline handling failed", task.Files)
	}
	if !strings.Contains(render(urls[1]), "sub.cdn.example.com") {
		t.Fatal("subdomain was not allowed")
	}
	cb, err := BuildCallbackPayload(task)
	if err != nil || !strings.Contains(string(cb), "X-Amz-Signature=keep%2Fexact") {
		t.Fatal("callback lost original URL", err, string(cb))
	}
	task.ResponseSummary = []byte(`{"candidates":[{"content":{"parts":[{"fileData":{"fileUri":"original"}}]}}]}`)
	for _, format := range []string{"openai_url", "gemini", "grok_video"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/?response_format="+format, nil)
		h.handleStandardResult(w, r, task, format)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "X-Amz-Signature=keep%2Fexact") {
			t.Fatal("format lost original", format, w.Code, w.Body.String())
		}
	}
	settings := management.Settings.Desired()
	settings.UpstreamLinkWhitelist = []string{}
	if err := management.Settings.Update(settings); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(render(urls[0]), "cdn.example.com") {
		t.Fatal("removal did not return proxy")
	}
}
