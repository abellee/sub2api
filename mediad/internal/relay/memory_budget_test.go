package relay

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"mediad/internal/config"
)

func TestConfiguredMemoryBudgetAccountsForUsageAndReservations(t *testing.T) {
	used := int64(256 << 20)
	b := memoryBudget{available: func() int64 { return 8 << 30 }, used: func() int64 { return used }, limit: 512 << 20}
	release, ok := b.try(192 << 20)
	if !ok {
		t.Fatal("budget should admit first allocation")
	}
	if _, ok := b.try(128 << 20); ok {
		t.Fatal("pending allocations overcommitted budget")
	}
	b.limit = 128 << 20
	if _, ok := b.try(1); ok {
		t.Fatal("lowered budget ignored existing usage")
	}
	release()
	release()
	b.limit = 1024 << 20
	release, ok = b.try(512 << 20)
	if !ok {
		t.Fatal("increased budget did not unblock admission")
	}
	release()
	b.limit = 0
	release, ok = b.try(2 << 30)
	if !ok {
		t.Fatal("automatic mode retained old budget")
	}
	release()
	b.available = func() int64 { return 600 << 20 }
	b.limit = 8 << 30
	if _, ok := b.try(128 << 20); ok {
		t.Fatal("configured budget overrode available memory")
	}
}

func TestMemoryConfigAppliesToWaitingReadersAndPersists(t *testing.T) {
	beforeLimit := mediaMemory.limit >> 20
	beforeAvailable, beforeUsed := mediaMemory.available, mediaMemory.used
	beforeGo := debug.SetMemoryLimit(-1)
	defer func() {
		ConfigureMemoryLimit(beforeLimit)
		mediaMemory.available, mediaMemory.used = beforeAvailable, beforeUsed
		debug.SetMemoryLimit(beforeGo)
	}()
	mediaMemory.available = func() int64 { return 8 << 30 }
	mediaMemory.used = func() int64 { return 256 << 20 }
	path := filepath.Join(t.TempDir(), "settings.json")
	settings, err := config.OpenSettings(path, config.Config{PersistCredentials: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewMemoryStore(nil)
	tracker := NewTracker(store, nil, nil, nil)
	defer tracker.Stop()
	h := NewManagementHandler(nil, store, tracker, "secret")
	h.Settings = settings
	update := func(body string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.handleConfig(w, httptest.NewRequest("PUT", "/management/config", strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("config: %d %s", w.Code, w.Body.String())
		}
	}
	update(`{"memory_limit_mib":256,"max_concurrent":1000000}`, 200)
	if _, ok := mediaMemory.try(1 << 20); ok {
		t.Fatal("live limit not enforced")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		release, err := mediaMemory.wait(ctx, 128<<20)
		if release != nil {
			release()
		}
		done <- err
	}()
	update(`{"memory_limit_mib":1024}`, 200)
	if err := <-done; err != nil {
		t.Fatal("reader did not resume", err)
	}
	update(`{"memory_limit_mib":-1}`, 400)
	if mediaMemory.limit != 1024<<20 {
		t.Fatal("rejected update changed running budget")
	}
	reopened, err := config.OpenSettings(path, config.Config{PersistCredentials: true})
	if err != nil || reopened.Active().MemoryLimitMiB != 1024 || reopened.Active().MaxConcurrent != 1000000 {
		t.Fatal("live config was not persisted", err)
	}
	update(`{"memory_limit_mib":0}`, 200)
	if mediaMemory.limit != 0 || debug.SetMemoryLimit(-1) != defaultGoMemoryLimit {
		t.Fatal("automatic mode did not restore original GC budget")
	}
}

func TestWarmFileCacheBudget(t *testing.T) {
	const mib = 1 << 20
	const limit = 4096 * mib
	// Before the 6 GiB increase: 563 MiB free, 1140 MiB active, no inactive pages.
	available := cgroupAvailable(limit, limit-563*mib, "active_file 1195376640\ninactive_file 0\nslab_reclaimable 664797184\n")
	if available != (563+256)*mib {
		t.Fatalf("warm cache: %d MiB", available/mib)
	}
	b := memoryBudget{available: func() int64 { return available }}
	release, ok := b.try((20*8 + 32) * mib)
	if !ok {
		t.Fatal("20 MiB edit rejected with clean file cache")
	}
	defer release()
	if _, ok := b.try(128 * mib); ok {
		t.Fatal("ignored concurrent reservation")
	}
	for _, tc := range []struct {
		stats  string
		credit int64
	}{
		{"active_file 200\ntotal_active_file 200\ninactive_file 100\n", 200},
		{"active_file 200\nfile_dirty 50\nfile_writeback 50\nfile_mapped 60\n", 20},
		{"total_active_file 200\ntotal_dirty 100\ntotal_writeback 50\ntotal_mapped_file 50\n", 0},
		{"inactive_file 250\nfile_dirty 300\n", 0},
		{"file 500\nshmem 500\nslab_reclaimable 400\nactive_file -1\n", 0},
	} {
		if got := cgroupAvailable(1000, 800, tc.stats); got != 200+tc.credit {
			t.Errorf("%q: available %d", tc.stats, got)
		}
	}
}

func TestUploadWaitsOnlyBeforeAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := memoryBudget{available: func() int64 { return memoryHeadroom + (40 << 20) }}
		held, ok := b.try(40 << 20)
		if !ok {
			t.Fatal("initial reservation")
		}
		time.AfterFunc(100*time.Millisecond, held)
		release, err := b.reserveUpload(t.Context(), 1<<20, false)
		if err != nil {
			t.Fatal(err)
		}
		release()
		stream, err := b.reserveUpload(t.Context(), MaxRelayBody, true)
		if err != nil || b.reserved != 8<<20 {
			t.Fatalf("stream budget %d: %v", b.reserved, err)
		}
		start := time.Now()
		if _, err := b.reserveUpload(t.Context(), 1<<20, false); err != context.DeadlineExceeded || time.Since(start) != 750*time.Millisecond {
			t.Fatalf("wait was not bounded: %v", err)
		}
		stream()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := b.reserveUpload(ctx, 0, true); err != context.Canceled || b.reserved != 0 {
			t.Fatalf("canceled upload reserved %d: %v", b.reserved, err)
		}
	})
}
