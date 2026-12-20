package relay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Keep both addresses outside ResultFile, which is also serialized for users.
type videoArchive struct {
	Attempted bool      `json:"attempted,omitempty"`
	Source    string    `json:"upstream_url"`
	URL       string    `json:"r2_url,omitempty"`
	Updated   time.Time `json:"updated_at,omitempty"`
}

type videoTicket struct {
	URL      string   `json:"download_url"`
	PartSize int64    `json:"part_size"`
	Parts    []string `json:"urls"`
}

func (t *Task) needsVideoCopy() bool {
	return t.Schema != nil && usageUnit(t.Schema) == UnitSecond &&
		(t.Usage == nil || t.Usage.Quantity <= 0 || t.ManualSettlement != nil || t.RecoveryAt != nil)
}

func (t *Task) remoteVideo(f ResultFile) bool {
	if !f.Remote || strings.HasPrefix(f.ContentType, "image/") {
		return false
	}
	return strings.HasPrefix(f.ContentType, "video/") || t.Usage != nil && t.Usage.Unit == UnitSecond || t.Schema != nil && usageUnit(t.Schema) == UnitSecond
}
func (t *Task) hasRemoteVideo() bool {
	if t.Status != StatusSucceeded || t.FilesAcknowledged {
		return false
	}
	for _, f := range t.Files {
		if t.remoteVideo(f) {
			return true
		}
	}
	return false
}
func (a videoArchive) needsRefresh(now time.Time) bool {
	return a.URL == "" || strings.Contains(a.URL, "X-Amz-Signature=") && now.Sub(a.Updated) > 5*24*time.Hour
}
func (t *Tracker) videoTicket(ctx context.Context, task *Task, f ResultFile, action string) (videoTicket, error) {
	payload, _ := json.Marshal(map[string]any{"event": "video.archive", "action": action, "task_id": task.ID, "file_id": f.ID, "user_id": task.UserID, "size": f.Size, "content_type": f.ContentType})
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	_, body, err := t.deliverRaw(ctx, "video.archive", payload)
	var ticket videoTicket
	if err != nil || json.Unmarshal(body, &ticket) != nil {
		return ticket, errors.New("archive request failed")
	}
	return ticket, nil
}

// Download before asking for upload authorization. A callback outage must not
// cost us a short-lived source. Only a complete, bounded file becomes reusable.
func (s *ResultStager) cacheVideo(ctx context.Context, mapping remoteFile, path string, meta ResultFile) (ResultFile, error) {
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		meta.Size = info.Size()
		if !strings.HasPrefix(meta.ContentType, "video/") {
			meta.ContentType = "video/mp4"
		}
		return meta, nil
	}
	resp, err := s.requestRemote(ctx, mapping, http.MethodGet, nil)
	if err != nil {
		return meta, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return meta, errors.New("video unavailable")
	}
	tmp, err := os.OpenFile(path+".part", os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0600)
	if err != nil {
		return meta, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, s.fileLimit()+1))
	if err != nil || n <= 0 || n > s.fileLimit() || meta.Size > 0 && n != meta.Size {
		return meta, errors.New("incomplete video")
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if ct == "" || ct == "application/octet-stream" {
		var sample [512]byte
		k, _ := tmp.ReadAt(sample[:], 0)
		ct = http.DetectContentType(sample[:k])
	}
	if !strings.HasPrefix(ct, "video/") {
		return meta, errors.New("not a video")
	}
	if err = tmp.Close(); err != nil {
		return meta, err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return meta, err
	}
	meta.Size, meta.ContentType = n, ct
	return meta, nil
}

func (t *Tracker) putVideo(ctx context.Context, task *Task, meta ResultFile, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	ticket, err := t.videoTicket(ctx, task, meta, "begin")
	if err != nil {
		return "", err
	}
	if ticket.PartSize <= 0 || int64(len(ticket.Parts)) != 1+(meta.Size-1)/ticket.PartSize {
		return "", errors.New("invalid upload ticket")
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var offset int64
	for _, part := range ticket.Parts {
		size := min(ticket.PartSize, meta.Size-offset)
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, part, io.NewSectionReader(file, offset, size))
		if err != nil {
			return "", err
		}
		req.ContentLength = size
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
		}
		if err != nil || resp.StatusCode/100 != 2 {
			_, _ = t.videoTicket(ctx, task, meta, "cancel")
			return "", errors.New("upload failed")
		}
		offset += size
	}
	done, err := t.videoTicket(ctx, task, meta, "complete")
	return done.URL, err
}

func (t *Tracker) archiveVideos(task *Task) bool {
	if task.VideoArchives == nil {
		task.VideoArchives = map[string]videoArchive{}
	}
	task.ArchiveError = ""
	for _, file := range task.Files {
		if !task.remoteVideo(file) {
			continue
		}
		a := task.VideoArchives[file.ID]
		if !a.needsRefresh(t.now()) {
			continue
		}
		mapping, err := t.remoteMapping(task.ID, file.ID)
		if err != nil {
			task.ArchiveError = "file"
			continue
		}
		a.Source = mapping.URL
		task.VideoArchives[file.ID] = a
		ctx, cancel := context.WithTimeout(t.ctx, 15*time.Minute)
		reason := t.archiveVideo(ctx, task, file, mapping, &a)
		cancel()
		if reason != "" {
			task.ArchiveError = reason
			continue
		}
		task.VideoArchives[file.ID] = a
		if !t.saveResult(task) {
			return false
		}
		_ = os.Remove(t.videoCachePath(task.ID, file.ID))
	}
	if task.ArchiveError == "" {
		return true
	}
	task.CallbackState = CallbackExhausted
	now := t.now()
	task.LastCallbackAt = &now
	t.saveResult(task)
	return false
}
func (t *Tracker) videoCachePath(task, file string) string {
	return filepath.Join(t.stager.Root, task, file+".video")
}
func (t *Tracker) archiveVideo(ctx context.Context, task *Task, file ResultFile, mapping remoteFile, a *videoArchive) string {
	path := t.videoCachePath(task.ID, file.ID)
	var link string
	if a.Attempted {
		existing, err := t.videoTicket(ctx, task, file, "lookup")
		if err != nil {
			return "r2Failed"
		}
		link = existing.URL
	}
	if link == "" {
		meta, err := t.resultStager().cacheVideo(ctx, mapping, path, file)
		if err != nil {
			return "file"
		}
		a.Attempted = true
		task.VideoArchives[file.ID] = *a
		if !t.saveResult(task) {
			return "r2Failed"
		}
		link, err = t.putVideo(ctx, task, meta, path)
		if err != nil {
			return "r2Failed"
		}
	}
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "r2Failed"
	}
	a.URL = link
	a.Updated = t.now()
	return ""
}

// Backfill retained exceptions and retry failed copies without starting billing.
func (t *Tracker) RetryVideoArchives() {
	if t.stager == nil || !t.CallbackSnapshot().Enabled {
		return
	}
	now := t.now()
	var ids []string
	t.store.mu.RLock()
	for _, task := range t.store.tasks {
		if task.CallbackState != CallbackExhausted || !task.hasRemoteVideo() {
			continue
		}
		if task.ArchiveError == "file" || task.ArchiveError != "" && task.LastCallbackAt != nil && now.Sub(*task.LastCallbackAt) < 5*time.Minute {
			continue
		}
		for _, file := range task.Files {
			if task.remoteVideo(file) && task.VideoArchives[file.ID].needsRefresh(now) {
				ids = append(ids, task.ID)
				break
			}
		}
	}
	t.store.mu.RUnlock()
	for _, id := range ids {
		t.Track(&Task{ID: id})
	}
}
