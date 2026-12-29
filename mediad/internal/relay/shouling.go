package relay

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const shoulingURL = "https://media.tokenfree.dev/shouling/callback"

// A subscription is per provider key. Two accounts may share one key.
// The callback path is fixed, so verify against the small set of configured secrets.
type videoSubscription struct {
	AccountID int64     `json:"account_id"`
	Secret    string    `json:"secret"`
	Enabled   bool      `json:"enabled"`
	Verified  bool      `json:"verified"`
	Error     string    `json:"error,omitempty"`
	Checked   time.Time `json:"checked"`
	LastEvent time.Time `json:"last_event"`
	Missed    time.Time `json:"missed"`
}
type videoHooks struct {
	config sync.Mutex
	mu     sync.RWMutex
	path   string
	keys   map[string]videoSubscription
}

func videoKey(key string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(key))) }
func (t *Tracker) LoadVideoHooks(path string) error {
	t.hooks.path = path
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &t.hooks.keys); err != nil {
		return err
	}
	// Event times already live on disk with the task, avoiding a second write per callback.
	t.store.mu.RLock()
	defer t.store.mu.RUnlock()
	for _, task := range t.store.tasks {
		if v := task.Video; v != nil {
			if s, ok := t.hooks.keys[v.Key]; ok && v.Inbox.At.After(s.LastEvent) {
				s.LastEvent = v.Inbox.At
				t.hooks.keys[v.Key] = s
			}
		}
	}
	return nil
}
func (v *videoHooks) get(key string) videoSubscription {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.keys[key]
}
func (v *videoHooks) update(key string, change func(*videoSubscription)) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.keys == nil {
		v.keys = make(map[string]videoSubscription)
	}
	old, ok := v.keys[key]
	next := old
	change(&next)
	v.keys[key] = next
	if v.path != "" {
		if err := WriteState(v.path, v.keys); err != nil {
			if ok {
				v.keys[key] = old
			} else {
				delete(v.keys, key)
			}
			return err
		}
	}
	return nil
}
func (s videoSubscription) healthy() bool {
	return s.Enabled && s.Verified && s.Error == "" && !s.Missed.After(s.LastEvent)
}

func (h *ManagementHandler) configureVideo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AccountID  int64  `json:"account_id"`
		Credential string `json:"credential"`
		Action     string `json:"action"`
	}
	if decodeJSONBody(w, r, &in, 16<<10) != nil || in.AccountID <= 0 || in.Credential == "" {
		writeError(w, 400, "invalid_account", "Invalid account")
		return
	}
	method := map[string]string{"enable": "PUT", "disable": "DELETE", "check": "GET"}[in.Action]
	if method == "" {
		writeError(w, 400, "invalid_action", "Invalid action")
		return
	}
	v := &h.tracker.hooks
	v.config.Lock()
	defer v.config.Unlock()
	key := videoKey(in.Credential)
	sub := v.get(key)
	if method == "PUT" && sub.Error == "verify" && h.now().Sub(sub.Checked) < 30*time.Second {
		writeJSON(w, 200, map[string]string{"error": "wait"})
		return
	}
	var data []byte
	if method == "PUT" {
		if sub.Secret == "" {
			var raw [32]byte
			rand.Read(raw[:])
			sub.Secret = hex.EncodeToString(raw[:])
			// Persist before PUT. The provider calls video.verify during this request.
			if err := v.update(key, func(s *videoSubscription) { s.Secret = sub.Secret; s.AccountID = in.AccountID }); err != nil {
				writeError(w, 503, "storage", "Cannot save signing key")
				return
			}
		}
		data, _ = json.Marshal(map[string]string{"url": shoulingURL, "secret": sub.Secret})
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, method, happyWanProvider+"/v1/video-callback", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer "+in.Credential)
	if method == "PUT" {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Transport: h.tracker.client.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	var result struct {
		Enabled *bool  `json:"enabled"`
		URL     string `json:"url"`
	}
	problem := ""
	if err != nil {
		problem = "connection"
	} else {
		defer resp.Body.Close()
		switch {
		case resp.StatusCode == 422:
			problem = "verify"
		case resp.StatusCode < 200 || resp.StatusCode >= 300:
			problem = "HTTP " + strconv.Itoa(resp.StatusCode)
		case method == "DELETE" && resp.StatusCode == 204:
			result.Enabled = new(bool)
		case json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&result) != nil || result.Enabled == nil:
			problem = "response"
		case method == "PUT" && !*result.Enabled || method == "DELETE" && *result.Enabled:
			problem = "response"
		case *result.Enabled && (result.URL != "" && result.URL != shoulingURL || method == "GET" && !sub.Verified):
			problem = "unverified"
		}
	}
	if err := v.update(key, func(s *videoSubscription) {
		s.AccountID = in.AccountID
		s.Checked = h.now()
		s.Error = problem
		if problem == "" {
			s.Enabled = *result.Enabled
			s.Verified = s.Enabled
			if method == "PUT" {
				s.Missed = time.Time{}
			}
		}
	}); err != nil {
		writeError(w, 503, "storage", "Cannot save callback state")
		return
	}
	writeJSON(w, 200, map[string]string{"error": problem})
}

type videoEvent struct {
	failureBody []byte

	ID         string `json:"event_id"`
	Event      string `json:"event"`
	Challenge  string `json:"challenge"`
	ProviderID string `json:"task_id"`
	ClientID   string `json:"client_task_id"`
	Status     string `json:"status"`
}

func (v *videoHooks) verify(r *http.Request, body []byte, now time.Time) string {
	stamp := r.Header.Get("X-Video-Timestamp")
	n, err := strconv.ParseUint(stamp, 10, 40)
	if err != nil || len(stamp) > 12 || int64(n) < now.Unix()-300 || int64(n) > now.Unix()+300 {
		return ""
	}
	sig := []byte(r.Header.Get("X-Video-Signature"))
	v.mu.RLock()
	defer v.mu.RUnlock()
	for key, sub := range v.keys {
		if sub.Secret == "" {
			continue
		}
		mac := hmac.New(sha256.New, []byte(sub.Secret))
		mac.Write([]byte(stamp + "."))
		mac.Write(body)
		if hmac.Equal(sig, []byte("sha256="+hex.EncodeToString(mac.Sum(nil)))) {
			return key
		}
	}
	return ""
}

func (t *Tracker) receiveVideo(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		w.WriteHeader(400)
		return
	}
	now := t.now()
	key := t.hooks.verify(r, body, now)
	if key == "" {
		w.WriteHeader(401)
		return
	}
	var e videoEvent
	if json.Unmarshal(body, &e) != nil || e.ID == "" || e.ID != r.Header.Get("X-Video-Event-ID") {
		w.WriteHeader(400)
		return
	}
	if e.Event == "video.verify" && e.Challenge != "" {
		writeJSON(w, 200, map[string]string{"challenge": e.Challenge})
		return
	}
	status := map[string]string{"video.accepted": "accepted", "video.submit_unknown": "submit_unknown", "video.succeeded": "completed", "video.failed": "failed"}[e.Event]
	if status == "" || status != e.Status || e.ClientID == "" || !safeID(e.ProviderID) || strings.Contains(e.ProviderID, "\\") {
		w.WriteHeader(400)
		return
	}
	if status == "failed" || status == "submit_unknown" {
		e.failureBody = body
	}
	code, wake := t.store.recordVideo(key, e, now)
	if wake {
		t.activeMu.Lock()
		if c := t.videoWake[e.ClientID]; c != nil {
			select {
			case c <- struct{}{}:
			default:
			}
		} else {
			t.trackLocked(e.ClientID)
		}
		t.activeMu.Unlock()
	}
	if code == 204 {
		t.scheduleNotification(e.ClientID)
		// Task storage is authoritative. A missed health update only keeps polling faster.
		t.hooks.mu.Lock()
		s := t.hooks.keys[key]
		s.LastEvent = now
		t.hooks.keys[key] = s
		t.hooks.mu.Unlock()
	}
	w.WriteHeader(code)
}

// The receiver records events and the notification worker acknowledges them. The worker owns all generation and billing transitions.
type videoInbox struct {
	Failure *videoError `json:"failure,omitempty"`

	Notifications []taskNotice `json:"notifications,omitempty"`
	IDs           []string     `json:"ids,omitempty"`
	Status        string       `json:"status,omitempty"`
	ProviderID    string       `json:"provider_id,omitempty"`
	At            time.Time    `json:"at"`
	Late          bool         `json:"late,omitempty"`
}

func (i videoInbox) terminal() bool { return i.Status == "completed" || i.Status == "failed" }

type videoWatch struct {
	Key          string     `json:"key"`
	Subscribed   bool       `json:"subscribed"`
	Inbox        videoInbox `json:"inbox"`
	Handled      string     `json:"handled,omitempty"`
	LastQuery    time.Time  `json:"last_query"`
	Queries      int        `json:"queries"`
	Source       string     `json:"source,omitempty"`
	Unknown      bool       `json:"unknown,omitempty"`
	RetryAt      *time.Time `json:"retry_at,omitempty"`
	Retried      bool       `json:"retried,omitempty"`
	Dormant      bool       `json:"dormant,omitempty"`
	FinalChecked bool       `json:"final_checked,omitempty"`
}

func (s *MemoryStore) recordVideo(key string, e videoEvent, now time.Time) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.tasks[e.ClientID]
	if prev == nil || prev.Video == nil || prev.Video.Key != key {
		return 404, false
	}
	inbox := prev.Video.Inbox
	if slices.Contains(inbox.IDs, e.ID) {
		return 204, false
	}
	if prev.UpstreamTaskID != "" && prev.UpstreamTaskID != e.ProviderID || inbox.ProviderID != "" && inbox.ProviderID != e.ProviderID {
		return 409, false
	}
	if inbox.terminal() || inbox.Status == e.Status || inbox.Status == "accepted" && e.Status == "submit_unknown" {
		return 204, false
	}
	task := cloneTask(prev)
	i := &task.Video.Inbox
	i.IDs = append(i.IDs, e.ID)
	if task.MonitorAttempt == "" && task.UserID != "" {
		i.Notifications = append(i.Notifications, taskNotice{Stage: e.Status, At: now})
	}
	i.Status, i.ProviderID, i.At = e.Status, e.ProviderID, now
	i.Failure = nil
	if len(e.failureBody) > 0 {
		i.Failure = parseVideoError(task, "callback", 0, e.failureBody)
	}
	i.Late = e.Status == "completed" && (task.Status == StatusFailed || task.Status == StatusRecoveryRequired)
	if task.Status == StatusFailed && i.Late && task.UpstreamTaskID == "" {
		task.UpstreamTaskID = e.ProviderID
	}
	if task.Status == StatusRecoveryRequired && task.videoWindowEnabled() {
		task.Video.FinalChecked = false
	}
	if err := s.persist(task); err != nil {
		return 503, false
	}
	s.tasks[task.ID] = task
	return 204, task.Status == StatusProcessing || task.Status == StatusSubmitting || task.Status == StatusRecoveryRequired && task.videoWindowEnabled()
}
