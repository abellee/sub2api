package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpstreamIndexIncrementalLifecycle(t *testing.T) {
	tracker, _, mux := upstreamLinksFixture(t)
	idx, root := tracker.store.upstream, tracker.stager.Root
	if err := idx.backfill(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "HEAD" {
			t.Error("unexpected media download")
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", "12")
	}))
	defer provider.Close()
	old := time.Now().Add(-time.Hour)
	task := &Task{ID: "mtask_save", UserID: "2", Status: StatusSucceeded, CallbackState: CallbackConfirmed, CompletedAt: &old, UpstreamURL: provider.URL}
	save := func(id, base string) ResultFile {
		t.Helper()
		file, err := tracker.resultStager().saveRemote(t.Context(), task, id, base+"/image?signature=preserve%2Fme")
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	check := func(domain string, count int) {
		t.Helper()
		w := upstreamLinksRequest(mux, "GET", "/upstream-links?domain="+domain, "", "admin")
		var page struct {
			Domains []upstreamDomain
			Links   []upstreamLink
			Total   int
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Total != count || len(page.Links) != count {
			t.Fatal(w.Body.String())
		}
		if count == 0 && len(page.Domains) != 0 {
			t.Fatal("stale domain", page.Domains)
		}
		if count > 0 && (len(page.Domains) != 1 || page.Domains[0].Whitelisted || !strings.HasSuffix(page.Links[0].URL, "signature=preserve%2Fme")) {
			t.Fatal("unexpected whitelist or signature")
		}
	}
	save("f0000", provider.URL)
	save("f0000", provider.URL)
	check("127.0.0.1", 1)
	// The same mapping now belongs to another domain.
	local := strings.Replace(provider.URL, "127.0.0.1", "localhost", 1)
	task.Files = []ResultFile{save("f0000", local), save("f0001", local)}
	if err := tracker.store.Create(task); err != nil {
		t.Fatal(err)
	}
	check("localhost", 2)
	if n, err := tracker.store.GCFiles(1, root); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	check("localhost", 2)
	if err := tracker.store.deleteResultFile(task.ID, "f0001", "2", root); err != nil {
		t.Fatal(err)
	}
	check("localhost", 1)
	groups, links, err := idx.page(t.Context(), "localhost", 0, 10)
	if err != nil || len(links) != 1 || !groups["localhost"].LastSeenAt.Equal(links[0].RecordedAt) {
		t.Fatal("incorrect latest after delete", err)
	}
	// A pending import cannot restore a deleted file or overwrite its replacement.
	if err := idx.importBatch(t.Context(), root, []upstreamCandidate{{task.ID, "f0000", "old.example"}, {task.ID, "f0001", "old.example"}}); err != nil {
		t.Fatal(err)
	}
	check("localhost", 1)
	if err := tracker.store.deleteResultFile(task.ID, "f0000", "2", root); err != nil {
		t.Fatal(err)
	}
	check("localhost", 0)

	task.ID = "mtask_gc"
	task.FilesAcknowledged = true
	task.Files = []ResultFile{save("f0000", provider.URL), save("f0001", provider.URL)}
	if err := tracker.store.Create(task); err != nil {
		t.Fatal(err)
	}
	check("127.0.0.1", 2)
	if n, err := tracker.store.GCFiles(1, root); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	check("127.0.0.1", 0)
	task.ID = "mtask_recovery"
	task.Status, task.CreatedAt = StatusRecoveryRequired, old
	task.Files = []ResultFile{save("f0000", provider.URL)}
	if err := tracker.store.Create(task); err != nil {
		t.Fatal(err)
	}
	if ids, err := tracker.store.ExpireRecovery(time.Now(), root, nil); err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	check("127.0.0.1", 0)
}

func TestUpstreamIndexBackfillRestart(t *testing.T) {
	root := t.TempDir()
	write := func(name string) {
		t.Helper()
		if err := WriteState(filepath.Join(root, "mtask_history", name+".remote"), remoteFile{URL: "https://img.example.com/?signature=hidden", Header: http.Header{"Authorization": {"private-key"}}}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 70 {
		write(fmt.Sprintf("f%04d", i))
	}
	write("invalid")
	if err := os.WriteFile(filepath.Join(root, "mtask_history", "f8000.remote"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	idx, err := openUpstreamIndex(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := idx.backfill(ctx, root); err == nil || !idx.incomplete.Load() {
		t.Fatal("interruption marked as complete")
	}
	idx.db.Close()
	start := func() *Tracker {
		tracker := NewTracker(NewMemoryStore(nil), nil, nil, nil)
		tracker.ConfigureFiles(root, 1024)
		tracker.StartUpstreamIndex()
		tracker.wg.Wait()
		t.Cleanup(tracker.Stop)
		return tracker
	}
	check := func(tracker *Tracker) {
		t.Helper()
		idx := tracker.store.upstream
		if idx == nil || idx.indexing.Load() || idx.incomplete.Load() {
			t.Fatal("import not ready")
		}
		groups, links, err := idx.page(t.Context(), "example.com", 0, 10)
		if err != nil || len(groups) != 1 || groups["example.com"].Count != 70 || len(links) != 10 {
			t.Fatal("incorrect backfill", err, groups)
		}
	}
	first := start()
	check(first)
	first.Stop()
	// A new unregistered file proves that reopening a complete index does not scan the tree.
	write("f9999")
	check(start())
	raw, err := os.ReadFile(filepath.Join(root, ".upstream-links.db"))
	if err != nil || strings.Contains(string(raw), "signature=hidden") || strings.Contains(string(raw), "private-key") {
		t.Fatal("index must not store credentials or URLs", err)
	}
}

func TestUpstreamIndexPageReads(t *testing.T) {
	tracker, _, _ := upstreamLinksFixture(t)
	idx := tracker.store.upstream
	if _, err := idx.db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<1000)
        INSERT INTO links SELECT 'mtask_'||i,'f0000','example.com',i FROM seq`); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		domain       string
		offset, want int
	}{{"", 0, 0}, {"example.com", 0, 10}, {"example.com", 990, 10}, {"example.com", 1000, 0}, {"another.net", 0, 0}} {
		groups, refs, err := idx.page(t.Context(), test.domain, test.offset, 10)
		if err != nil || groups["example.com"].Count != 1000 {
			t.Fatal(groups, err)
		}
		reads := 0
		links := resolveUpstreamLinks(test.domain, refs, func(task, file string) (remoteFile, error) {
			reads++
			return remoteFile{URL: "https://example.com/" + task + "/" + file}, nil
		})
		if reads != test.want || len(links) != test.want {
			t.Fatalf("%+v: read %d mappings, got %d links", test, reads, len(links))
		}
	}
}

func BenchmarkUpstreamIndex(b *testing.B) {
	tracker := NewTracker(NewMemoryStore(nil), nil, nil, nil)
	tracker.ConfigureFiles(b.TempDir(), 1024)
	tracker.StartUpstreamIndex()
	tracker.wg.Wait()
	b.Cleanup(tracker.Stop)
	idx := tracker.store.upstream
	if _, err := idx.db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<100000)
        INSERT INTO links SELECT 'mtask_'||i,'f0000','example.com',i FROM seq`); err != nil {
		b.Fatal(err)
	}
	for i := 99991; i <= 100000; i++ {
		if err := WriteState(filepath.Join(tracker.stager.Root, fmt.Sprintf("mtask_%d", i), "f0000.remote"), remoteFile{URL: "https://example.com/image"}); err != nil {
			b.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, domain string
		want         int
	}{{"domains", "", 0}, {"latest10", "example.com", 10}} {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				groups, refs, err := idx.page(b.Context(), tc.domain, 0, 10)
				if err != nil || groups["example.com"].Count != 100000 || len(resolveUpstreamLinks(tc.domain, refs, tracker.remoteMapping)) != tc.want {
					b.Fatal(err)
				}
			}
		})
	}
}
