package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMediaCallbackPayload(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Media-Error-Status", "200")
		fmt.Fprint(w, `{"error":{"message":"未通过内容安全审核 private https://provider.invalid/token"}}`)
	}))
	defer remote.Close()
	h := &MediaHubRelayHandler{client: remote.Client(), cfg: MediaHubConfig{MediadBaseURL: remote.URL, RelaySecret: "internal"}}
	ctx := context.Background()
	n := mediahub.TaskNotification{UserID: 2, KeyID: 2, TaskID: "mtask_2", URLs: []string{"https://files.example/downloads/mtask_2/f0001.mp4?token=signed"}, State: []byte(`{"status":"failed","error_message":"private diagnostic"}`)}
	for stage, status := range map[string]string{"accepted": "processing", "submit_unknown": "submitting", "succeeded": "succeeded", "failed": "failed"} {
		n.Status = stage
		body, err := h.notificationBody(ctx, n)
		require.NoError(t, err)
		require.Equal(t, n.TaskID, body["task_id"])
		require.Equal(t, "task."+stage, body["event"])
		require.Equal(t, status, body["status"])
		require.Equal(t, n.TaskID+"."+stage, body["event_id"])
		if stage == "succeeded" {
			require.Equal(t, n.URLs[0], body["url"])
			require.Equal(t, n.URLs, body["urls"])
		} else {
			require.NotContains(t, body, "url")
			require.NotContains(t, body, "urls")
		}
		if stage == "failed" {
			require.Equal(t, mediaSafetyMessage, body["error"].(gin.H)["message"])
		} else {
			require.NotContains(t, body, "error")
		}
	}
	n.Status = "succeeded"
	n.URLs = []string{"https://provider.invalid/video"}
	_, err := h.notificationBody(ctx, n)
	require.Error(t, err)
}

func TestMediaCallbackSignedStages(t *testing.T) {
	count := 0
	const secret = "internal"
	server := mediahub.NewSettleServer(func() string { return secret }, mediaResultSinkFunc(func(mediahub.SettleRequest) error { t.Fatal("unexpected settlement"); return nil }), time.Hour)
	server.Notify = func(ctx context.Context, n mediahub.TaskNotification) error {
		count++
		if count == 1 {
			return fmt.Errorf("retry")
		}
		require.EqualValues(t, 2, n.UserID)
		return nil
	}
	send := func(stage, key string, want int) {
		raw, _ := json.Marshal(gin.H{"event": "task.notification", "user_id": "2", "task_id": "mtask_2", "received_at": time.Now(), "status": stage})
		r := httptest.NewRequest("POST", "/internal/media/settle", bytes.NewReader(raw))
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		r.Header.Set(mediahub.HeaderTimestamp, stamp)
		r.Header.Set(mediahub.HeaderSignature, mediahub.Sign(key, stamp, r.Method, r.URL.Path, raw))
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		require.Equal(t, want, w.Code)
	}
	send("accepted", "incorrect", 401)
	send("accepted", secret, 503)
	send("accepted", secret, 204)
	send("accepted", secret, 204)
	send("succeeded", secret, 204)
	require.Equal(t, 3, count)
}
