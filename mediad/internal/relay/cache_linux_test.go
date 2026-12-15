package relay

import (
	"bytes"
	"io"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLargeRequestCacheHintPreservesFile(t *testing.T) {
	store, err := NewDiskStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	body := bytes.Repeat([]byte("test-reference"), 1<<17)
	task := &Task{ID: "cache_hint", UserID: "2", KeyID: "2", Status: StatusQueued, Request: &UpstreamRequest{Body: body}}
	if err := store.Create(task); err != nil {
		t.Fatal(err)
	}
	f, err := store.openPayload(task.ID, task.RequestData)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for range 2 {
		reader, _, err := store.requestReader(task)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(reader)
		if err != nil || !bytes.Equal(got, body) {
			t.Fatalf("request changed: %v", err)
		}
		before, statErr := cachedPages(f.File)
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
		if after, err := cachedPages(f.File); err == nil && statErr == nil {
			t.Logf("cached pages before/after close: %d/%d", before, after)
		}
	}
}

func cachedPages(f *os.File) (uint64, error) {
	var stats unix.Cachestat_t
	err := unix.Cachestat(uint(f.Fd()), &unix.CachestatRange{}, &stats, 0)
	return stats.Cache, err
}
