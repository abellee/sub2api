package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMediaLibraryNewTasksWithoutFiles(t *testing.T) {
	links, _ := mediaLinkFixture(t)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			UserID int64 `json:"user_id"`
			Watch  string
			Kind   string
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.UserID != 2 || in.Watch != "previous" || in.Kind != "video" {
			t.Error("unexpected library subscription", in)
		}
		fmt.Fprint(w, `{"watch_cursor":"mtask_new","tasks":[{"task_id":"mtask_new","kind":"video","status":"queued","created_at":"2026-12-26T08:00:00Z"}]}`)
	}))
	defer remote.Close()
	defaults := DefaultMediaHubSettings()
	defaults.MediadBaseURL, defaults.ManagementToken = remote.URL, "management"
	defaults.StorePath = filepath.Join(t.TempDir(), "bindings.json")
	h, err := NewMediaHubController(filepath.Join(t.TempDir(), "settings.json"), defaults, nil, links)
	require.NoError(t, err)
	router := gin.New()
	h.RegisterUser(router.Group("", func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2}) }))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/media-files?view=tasks&kind=video&watch=previous&user_id=999", nil))
	require.Equal(t, 200, w.Code)
	var out struct {
		Data struct {
			Items []libraryItem
			Tasks []libraryTaskInfo
			Watch string `json:"watch_cursor"`
		}
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	require.Equal(t, "mtask_new", out.Data.Watch)
	require.Empty(t, out.Data.Items)
	require.Len(t, out.Data.Tasks, 1)
	require.Equal(t, "queued", out.Data.Tasks[0].Status)
	require.Nil(t, out.Data.Tasks[0].CompletedAt)
}

func TestMediaLibraryTaskView(t *testing.T) {
	links, _ := mediaLinkFixture(t)
	ctx := context.Background()
	req := mediahub.SettleRequest{UserID: 2, APIKeyID: 7, TaskID: "mtask_done", Files: []mediahub.ResultFile{
		{ID: "f0000", DownloadURL: "https://media.example/movie", Remote: true, ContentType: "video/mp4"},
		{ID: "f0001", DownloadURL: "https://media.example/deleted", Remote: true, ContentType: "video/mp4"},
	}}
	require.NoError(t, links.Prepare(ctx, req, "https://media.example"))
	require.NoError(t, links.MarkReady(ctx, 2, req.TaskID))
	records, err := links.List(ctx, 2, req.TaskID)
	require.NoError(t, err)
	for _, f := range records {
		if f.FileID == "f0001" {
			require.NoError(t, links.MarkUserDeleted(ctx, 2, f))
		}
	}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			UserID int64 `json:"user_id"`
			Kind   string
			IDs    []string
		}
		if r.URL.Path != "/management/library/tasks" || json.NewDecoder(r.Body).Decode(&in) != nil || in.UserID != 2 || in.Kind != "video" || len(in.IDs) != 3 {
			t.Error("incorrect task scope", in)
		}
		fmt.Fprint(w, `{"tasks":[
  {"task_id":"mtask_busy","status":"processing","progress":0,"private":"private"},
  {"task_id":"mtask_failed","status":"failed","progress":42,"completed_at":"2026-12-26T08:11:01Z"},
  {"task_id":"mtask_done","status":"succeeded","progress":100,"created_at":"2026-12-26T08:00:00Z","completed_at":"2026-12-26T08:01:00Z","files":[{"file_id":"f0000","remote":true},{"file_id":"f0001","remote":true}]}]}`)
	}))
	defer remote.Close()
	defaults := DefaultMediaHubSettings()
	defaults.MediadBaseURL, defaults.ManagementToken = remote.URL, "management"
	defaults.StorePath = filepath.Join(t.TempDir(), "bindings.json")
	h, err := NewMediaHubController(filepath.Join(t.TempDir(), "settings.json"), defaults, nil, links)
	require.NoError(t, err)
	router := gin.New()
	h.RegisterUser(router.Group("", func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2}) }))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/media-files?view=tasks&kind=video&user_id=999&ids=mtask_busy,mtask_failed,mtask_done", nil))
	require.Equal(t, 200, w.Code)
	require.NotContains(t, w.Body.String(), "private")
	var out struct {
		Data struct {
			Items []libraryItem
			Tasks []libraryTaskInfo
		}
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	require.Len(t, out.Data.Tasks, 3)
	require.Equal(t, 0.0, *out.Data.Tasks[0].Progress)
	require.Nil(t, out.Data.Tasks[0].CompletedAt)
	require.Equal(t, "2026-12-26T08:11:01Z", out.Data.Tasks[1].CompletedAt.Format(time.RFC3339))
	require.Equal(t, "2026-12-26T08:00:00Z", out.Data.Tasks[2].CreatedAt.Format(time.RFC3339))
	require.Len(t, out.Data.Items, 1)
	require.True(t, out.Data.Items[0].Remote)
	require.Equal(t, "https://media.example/movie", out.Data.Items[0].DownloadURL)
}

func TestMediaLibraryBusyDeletionKeepsRecordAndCanRetry(t *testing.T) {
	links, _ := mediaLinkFixture(t)
	ctx := context.Background()
	request := mediahub.SettleRequest{UserID: 2, APIKeyID: 7, TaskID: "mtask_busy_library", Files: []mediahub.ResultFile{{ID: "f0000", DownloadURL: "https://media.example/download", Size: 1, SHA256: strings.Repeat("a", 64), ContentType: "image/png"}}}
	require.NoError(t, links.Prepare(ctx, request, "https://media.example"))
	require.NoError(t, links.MarkReady(ctx, 2, request.TaskID))
	records, _, err := links.LibraryPage(ctx, 2, "", "")
	require.NoError(t, err)
	require.Len(t, records, 1)
	busy := true
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/management/files/delete", r.URL.Path)
		var in struct {
			UserID int64              `json:"user_id"`
			Files  []libraryFileState `json:"files"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&in))
		require.EqualValues(t, 2, in.UserID)
		require.Len(t, in.Files, 1)
		in.Files[0].Deleted, in.Files[0].Busy = !busy, busy
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"files": in.Files}))
	}))
	defer remote.Close()
	defaults := DefaultMediaHubSettings()
	defaults.MediadBaseURL, defaults.ManagementToken = remote.URL, "private"
	defaults.StorePath = filepath.Join(t.TempDir(), "bindings.json")
	h, err := NewMediaHubController(filepath.Join(t.TempDir(), "settings.json"), defaults, nil, links)
	require.NoError(t, err)
	router := gin.New()
	user := router.Group("", func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2}) })
	h.RegisterUser(user)
	remove := func() map[string][]string {
		r := httptest.NewRequest("POST", "/media-files/delete", strings.NewReader(fmt.Sprintf(`{"ids":[%q]}`, records[0].ID)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, 200, w.Code)
		var out struct {
			Data map[string][]string `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		return out.Data
	}
	result := remove()
	require.Equal(t, []string{records[0].ID}, result["busy_ids"])
	require.Equal(t, []string{records[0].ID}, result["failed_ids"])
	record, err := links.Get(ctx, 2, records[0].ID)
	require.NoError(t, err)
	require.Nil(t, record.DeletedAt)
	busy = false
	result = remove()
	require.Empty(t, result["busy_ids"])
	require.Equal(t, []string{records[0].ID}, result["deleted_ids"])
	record, err = links.Get(ctx, 2, records[0].ID)
	require.NoError(t, err)
	require.NotNil(t, record.DeletedAt)
}

func TestMediaLibraryRetentionUsesActiveSettingsAndHidesSecrets(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		minutes    int64
		disk       int
	}{
		{"minutes", `{"active":{"file_retention_minutes":5,"relay_secret":"private-relay"},"settings":{"file_retention_minutes":90}}`, 200, 5, 0},
		{"legacy hours", `{"active":{"file_retention_hours":72}}`, 200, 4320, 0},
		{"forever takes precedence", `{"active":{"file_retention_minutes":0,"file_retention_hours":72}}`, 200, 0, 0},
		{"disk pressure", `{"active":{"file_retention_minutes":0,"disk_usage_threshold_percent":85}}`, 200, 0, 85},
		{"invalid disk threshold", `{"active":{"file_retention_minutes":30,"disk_usage_threshold_percent":101}}`, 503, 0, 0},
		{"missing", `{"active":{}}`, 503, 0, 0},
		{"invalid", `{"active":{"file_retention_minutes":-1}}`, 503, 0, 0},
		{"overflow", `{"active":{"file_retention_hours":9223372036854775807}}`, 503, 0, 0},
		{"offline", ``, 503, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != http.MethodGet || r.URL.Path != "/management/config" || r.Header.Get("Authorization") != "Bearer private-token" {
					t.Error("incorrect management request")
				}
				if tc.body == "" {
					w.WriteHeader(503)
				}
				_, _ = w.Write([]byte(tc.body))
			}))
			defer remote.Close()
			settings, err := mediahub.OpenSettings(filepath.Join(t.TempDir(), "settings.json"), mediahub.Settings{MediadBaseURL: remote.URL, ManagementToken: "private-token", StorePath: filepath.Join(t.TempDir(), "bindings.json"), ForwardSeconds: 60, ManagementSeconds: 30})
			if err != nil {
				t.Fatal(err)
			}
			h := &MediaHubController{settings: settings, links: &mediahub.ResultLinkStore{}}
			router := gin.New()
			h.RegisterUser(router.Group("", func(c *gin.Context) {
				if c.GetHeader("Authorization") != "" {
					c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
				}
			}))
			anonymous := httptest.NewRecorder()
			router.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, "/media-files/retention", nil))
			if anonymous.Code != 401 || calls != 0 {
				t.Fatal("anonymous request reached media service")
			}
			request := httptest.NewRequest(http.MethodGet, "/media-files/retention", nil)
			request.Header.Set("Authorization", "owner")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, request)
			if w.Code != tc.status || strings.Contains(w.Body.String(), "private-") || strings.Contains(w.Body.String(), "relay_secret") {
				t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
			}
			if tc.status == 200 {
				var out struct {
					Data map[string]int64 `json:"data"`
				}
				if json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Data) != 2 || out.Data["file_retention_minutes"] != tc.minutes || out.Data["disk_usage_threshold_percent"] != int64(tc.disk) {
					t.Fatal("incorrect retention", w.Body.String())
				}
			}
		})
	}
}

func TestMediaLibraryIsolationPaginationAndDeletion(t *testing.T) {
	links, db := mediaLinkFixture(t)
	ctx := context.Background()
	for i := 0; i < 205; i++ {
		req := mediahub.SettleRequest{UserID: 42, APIKeyID: 7, TaskID: fmt.Sprintf("mtask_library_%d", i), Files: []mediahub.ResultFile{{ID: "f0000", DownloadURL: "https://media.example/download", Size: 1, SHA256: strings.Repeat("a", 64), ContentType: "image/png"}}}
		if i%4 == 0 {
			req.Files[0].ContentType = "video/mp4"
		}
		if err := links.Prepare(ctx, req, "https://media.example"); err != nil {
			t.Fatal(err)
		}
		if err := links.MarkReady(ctx, 42, req.TaskID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE media_generation_files SET created_at=$1 WHERE task_id=$2`, time.Date(2026, 11, 9, 0, 0, i/2, 0, time.UTC), req.TaskID); err != nil {
			t.Fatal(err)
		}
	}
	var deletedRefs int
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private" {
			t.Error("missing management credential")
		}
		var in struct {
			UserID int64 `json:"user_id"`
			Files  []struct {
				TaskID string `json:"task_id"`
				FileID string `json:"file_id"`
			} `json:"files"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&in) != nil || in.UserID != 42 || len(in.Files) > 50 {
			t.Error("invalid owner or batch")
		}
		states := make([]libraryFileState, 0, len(in.Files))
		for _, file := range in.Files {
			expiry := time.Now().Add(time.Hour)
			states = append(states, libraryFileState{TaskID: file.TaskID, FileID: file.FileID, Available: true, ExpiresAt: &expiry, Deleted: true})
		}
		if r.URL.Path == "/management/files/delete" {
			deletedRefs += len(in.Files)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"files": states})
	}))
	defer remote.Close()
	defaults := DefaultMediaHubSettings()
	defaults.Enabled = false
	defaults.MediadBaseURL = remote.URL
	defaults.ManagementToken = "private"
	defaults.StorePath = filepath.Join(t.TempDir(), "bindings.json")
	h, err := NewMediaHubController(filepath.Join(t.TempDir(), "settings.json"), defaults, nil, links)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	user := router.Group("", func(c *gin.Context) {
		if c.GetHeader("Authorization") != "" {
			id := int64(42)
			if c.GetHeader("Authorization") == "other" {
				id = 43
			}
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: id})
		}
	})
	h.RegisterUser(user)
	request := func(method, path, body, auth string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/media-files", "", ""); w.Code != 401 {
		t.Fatal("anonymous list", w.Code)
	}
	ids := []string{}
	cursor := ""
	for {
		w := request("GET", "/media-files?after="+cursor, "", "owner")
		var out struct {
			Data struct {
				Items []struct {
					ID        string     `json:"id"`
					ExpiresAt *time.Time `json:"expires_at"`
				} `json:"items"`
				Next string `json:"next_cursor"`
			} `json:"data"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Body.String())
		}
		for _, item := range out.Data.Items {
			if item.ExpiresAt == nil {
				t.Fatal("missing countdown")
			}
			ids = append(ids, item.ID)
		}
		cursor = out.Data.Next
		if cursor == "" {
			break
		}
	}
	if len(ids) != 205 {
		t.Fatal("library truncated", len(ids))
	}
	seen := map[string]bool{}
	var previous *mediahub.ResultLink
	for _, id := range ids {
		record, err := links.Get(ctx, 42, id)
		if err != nil || seen[id] || (previous != nil && (record.CreatedAt.After(previous.CreatedAt) || (record.CreatedAt.Equal(previous.CreatedAt) && record.ID > previous.ID))) {
			t.Fatal("pagination skipped, repeated or reordered results", id, err)
		}
		seen[id], previous = true, record
	}
	videoCount, after := 0, ""
	for {
		w := request("GET", "/media-files?kind=video&after="+after, "", "owner")
		var out struct {
			Data struct {
				Items []mediahub.ResultLink `json:"items"`
				Next  string                `json:"next_cursor"`
			} `json:"data"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Body.String())
		}
		for _, item := range out.Data.Items {
			if item.ContentType != "video/mp4" {
				t.Fatal("wrong filtered media type")
			}
		}
		videoCount += len(out.Data.Items)
		after = out.Data.Next
		if after == "" {
			break
		}
	}
	if videoCount != 52 {
		t.Fatal("filtered pagination truncated", videoCount)
	}
	if w := request("GET", "/media-files?kind=invalid", "", "owner"); w.Code != 400 {
		t.Fatal("invalid filter accepted")
	}
	body := fmt.Sprintf(`{"ids":[%q]}`, ids[0])
	if w := request("POST", "/media-files/delete", body, "other"); w.Code != 200 || deletedRefs != 0 {
		t.Fatal("cross-user deletion reached media service")
	}
	if w := request("POST", "/media-files/delete", body, "owner"); w.Code != 200 || deletedRefs != 1 {
		t.Fatal("file not deleted", w.Body.String())
	}
	if err := links.MarkReady(ctx, 42, "mtask_library_0"); err != nil {
		t.Fatal(err)
	}
	if record, err := links.Get(ctx, 42, ids[0]); err != nil || record.Status != "deleted" || record.DownloadURL != "" || record.DeleteReason != "user_deleted" {
		t.Fatal("deleted record visible")
	}
	if w := request("POST", "/media-files/delete", body, "owner"); w.Code != 200 || deletedRefs != 1 {
		t.Fatal("retry was not idempotent")
	}
	var tombstones int
	if err := db.QueryRow(`SELECT COUNT(*) FROM media_generation_files WHERE deleted_at IS NOT NULL`).Scan(&tombstones); err != nil || tombstones != 1 {
		t.Fatal("deletion marker missing")
	}
	large, _ := json.Marshal(map[string]any{"ids": ids[:51]})
	if w := request("POST", "/media-files/delete", string(large), "owner"); w.Code != 400 {
		t.Fatal("oversized batch accepted")
	}
}
