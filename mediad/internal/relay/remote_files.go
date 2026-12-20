package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Request headers stay on the media server. Only admins can see archived sources.
type remoteFile struct {
	URL    string      `json:"url"`
	Header http.Header `json:"header,omitempty"`
}

func readRemoteFile(r io.Reader) (remoteFile, error) {
	var file remoteFile
	err := json.NewDecoder(io.LimitReader(r, 64<<10)).Decode(&file)
	u, parseErr := url.Parse(file.URL)
	if err != nil || parseErr != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return remoteFile{}, fmt.Errorf("invalid upstream file mapping")
	}
	return file, nil
}

func (s *ResultStager) fileLimit() int64 {
	if s.MaxBytes > 0 {
		return s.MaxBytes
	}
	return 512 << 20
}

func remoteSize(resp *http.Response) int64 {
	if resp.StatusCode == http.StatusPartialContent {
		_, total, _ := strings.Cut(resp.Header.Get("Content-Range"), "/")
		size, _ := strconv.ParseInt(total, 10, 64)
		return max(0, size)
	}
	return max(0, resp.ContentLength)
}

func (s *ResultStager) requestRemote(ctx context.Context, file remoteFile, method string, headers http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, file.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header = file.Header.Clone()
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	for _, name := range []string{"Range", "If-Range", "If-None-Match", "If-Modified-Since"} {
		if v := headers.Get(name); v != "" {
			req.Header.Set(name, v)
		}
	}
	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	c := *client
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if next.URL.Scheme != "http" && next.URL.Scheme != "https" {
			return fmt.Errorf("invalid result URL scheme")
		}
		// Custom credential headers need the same protection as Authorization.
		if next.URL.Scheme != req.URL.Scheme || next.URL.Host != req.URL.Host {
			for name := range file.Header {
				next.Header.Del(name)
			}
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(next, via)
		}
		if len(via) >= 10 {
			return fmt.Errorf("too many download redirects")
		}
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if remoteSize(resp) > s.fileLimit() && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("result exceeds maximum file size")
	}
	return resp, nil
}

func (s *ResultStager) recordDownloadError(task *Task, resp *http.Response) {
	if s.store != nil {
		if _, err := s.store.recordUpstreamError(task, "download", resp, resp.Body, nil); err != nil {
			log.Printf("[mediad] persist upstream error %s (download): %v", task.ID, err)
		}
	}
}

var errRangeUnsupported = errors.New("upstream does not support partial downloads")

func (s *ResultStager) saveRemote(ctx context.Context, task *Task, id, ref string) (ResultFile, error) {
	u, err := url.Parse(ref)
	if err != nil {
		return ResultFile{}, fmt.Errorf("invalid result URL")
	}
	base, err := url.Parse(task.UpstreamURL)
	if err != nil {
		return ResultFile{}, fmt.Errorf("invalid upstream URL")
	}
	u = base.ResolveReference(u)
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ResultFile{}, fmt.Errorf("invalid result URL scheme")
	}
	file := remoteFile{URL: u.String(), Header: make(http.Header)}
	if base.Scheme == u.Scheme && base.Host == u.Host && task.Schema != nil {
		for name, tmpl := range task.Schema.Request.Credential {
			file.Header.Set(name, renderTaskTemplate(tmpl, task))
		}
	}
	// A known exception needs the full result. Some video URLs can only be read once.
	var meta ResultFile
	if !task.needsVideoCopy() {
		meta, err = s.probeRemote(ctx, task, id, ref, file)
		if err == nil {
			return s.saveRemoteMapping(task, meta, file, u.Hostname())
		}
		if task.Schema == nil || usageUnit(task.Schema) != UnitSecond {
			return ResultFile{}, err
		}
	}
	if task.VideoArchives == nil {
		task.VideoArchives = map[string]videoArchive{}
	}
	task.VideoArchives[id] = videoArchive{Source: file.URL}
	// A server rejecting HEAD and Range may still support a normal download.
	if err != nil && err != errRangeUnsupported {
		return ResultFile{}, err
	}
	if err := os.MkdirAll(filepath.Join(s.Root, task.ID), 0700); err != nil {
		return ResultFile{}, err
	}
	meta = ResultFile{Remote: true, ID: id, Path: filepath.ToSlash(filepath.Join(task.ID, id))}
	meta, err = s.cacheVideo(ctx, file, filepath.Join(s.Root, task.ID, id+".video"), meta)
	if err != nil {
		return ResultFile{}, err
	}
	return s.saveRemoteMapping(task, meta, file, u.Hostname())
}

func (s *ResultStager) probeRemote(ctx context.Context, task *Task, id, ref string, file remoteFile) (ResultFile, error) {
	// Read headers first; only sniff a small prefix when HEAD cannot describe the file.
	var resp *http.Response
	var err error
	ct := ""
	size := int64(0)
	// A late settlement needs a readable result, even when HEAD still reports success.
	if task.ManualSettlement == nil {
		resp, _ = s.requestRemote(ctx, file, http.MethodHead, nil)
	}
	if resp != nil {
		ct, _, _ = mime.ParseMediaType(resp.Header.Get("Content-Type"))
		size = remoteSize(resp)
		resp.Body.Close()
	}
	if resp == nil || resp.StatusCode < 200 || resp.StatusCode >= 300 || size == 0 || ct == "" || ct == "application/octet-stream" {
		resp, err = s.requestRemote(ctx, file, http.MethodGet, http.Header{"Range": {"bytes=0-511"}})
		if err != nil {
			return ResultFile{}, fmt.Errorf("upstream file metadata unavailable")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			switch resp.StatusCode {
			case http.StatusBadRequest, http.StatusMethodNotAllowed, http.StatusRequestedRangeNotSatisfiable, http.StatusNotImplemented:
				return ResultFile{}, errRangeUnsupported
			}
			s.recordDownloadError(task, resp)
			return ResultFile{}, fmt.Errorf("download status %d", resp.StatusCode)
		}
		ct, _, _ = mime.ParseMediaType(resp.Header.Get("Content-Type"))
		size = remoteSize(resp)
		sample, err := io.ReadAll(io.LimitReader(resp.Body, 512))
		if err != nil || len(sample) == 0 {
			return ResultFile{}, fmt.Errorf("empty or unreadable result file")
		}
		if ct == "" || ct == "application/octet-stream" {
			ct = http.DetectContentType(sample)
		}
		if task.ManualSettlement != nil && !isMediaResponse(ct, sample) {
			return ResultFile{}, fmt.Errorf("upstream did not return media")
		}
	}
	if size > s.fileLimit() {
		return ResultFile{}, fmt.Errorf("result exceeds maximum file size")
	}
	if ref == videoContentURL(task) && !strings.HasPrefix(ct, "video/") {
		return ResultFile{}, fmt.Errorf("video content endpoint returned a non-video response")
	}
	meta := ResultFile{Remote: true, ID: id, Path: filepath.ToSlash(filepath.Join(task.ID, id)), Size: size, ContentType: ct}
	return meta, nil
}
func (s *ResultStager) saveRemoteMapping(task *Task, meta ResultFile, file remoteFile, host string) (ResultFile, error) {
	id := meta.ID
	dir := filepath.Join(s.Root, task.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return ResultFile{}, err
	}
	// A separate suffix keeps older servers from serving private mappings as media.
	if err := WriteState(filepath.Join(dir, id+".remote"), file); err != nil {
		return ResultFile{}, err
	}
	if s.store != nil && s.store.upstream != nil {
		s.store.upstream.record(task.ID, id, host)
	}
	if err := WriteState(filepath.Join(dir, id+".json"), meta); err != nil {
		return ResultFile{}, err
	}
	return meta, nil
}

func (h *RelayHandler) serveRemoteFile(w http.ResponseWriter, r *http.Request, task *Task, meta ResultFile, mapping io.Reader, public bool) {
	var file remoteFile
	var err error
	if a := task.VideoArchives[meta.ID]; a.URL != "" {
		file.URL = a.URL
		// A proxy download link issued before the failed callback may outlive
		// the private bucket's original signature.
		if a.needsRefresh(h.tracker.now()) {
			ticket, lookupErr := h.tracker.videoTicket(r.Context(), task, meta, "lookup")
			if lookupErr != nil || ticket.URL == "" {
				writeError(w, 502, "file_unavailable", "archived video unavailable")
				return
			}
			file.URL = ticket.URL
		}
	} else {
		file, err = readRemoteFile(mapping)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s := h.tracker.resultStager()
	var resp *http.Response
	// An R2 GET signature does not authorize HEAD.
	signedHead := r.Method == http.MethodHead && strings.Contains(file.URL, "X-Amz-Signature=")
	if !signedHead {
		resp, err = s.requestRemote(r.Context(), file, r.Method, r.Header)
	}
	if signedHead || err == nil && r.Method == http.MethodHead && (resp.StatusCode == 405 || resp.StatusCode == 501) {
		if resp != nil {
			resp.Body.Close()
		}
		resp, err = s.requestRemote(r.Context(), file, http.MethodGet, http.Header{"Range": {"bytes=0-0"}})
		if err == nil && resp.StatusCode == http.StatusPartialContent {
			size := remoteSize(resp)
			resp.StatusCode = http.StatusOK
			resp.Header.Del("Content-Range")
			resp.Header.Del("Content-Length")
			if size > 0 {
				resp.Header.Set("Content-Length", strconv.FormatInt(size, 10))
			}
		}
	}
	if err != nil {
		writeError(w, 502, "file_unavailable", "upstream media file unavailable")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 206 && resp.StatusCode != 304 && resp.StatusCode != 416 {
		s.recordDownloadError(task, resp)
		status := http.StatusBadGateway
		if resp.StatusCode == 404 || resp.StatusCode == 410 {
			status = resp.StatusCode
		}
		writeError(w, status, "file_unavailable", "upstream media file unavailable")
		return
	}
	for _, name := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if value := resp.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", meta.ContentType)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if public {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": downloadFilename(meta)}))
	}
	if resp.StatusCode == 416 {
		w.Header().Del("Content-Length")
		w.WriteHeader(resp.StatusCode)
		return
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead || resp.StatusCode == 304 {
		return
	}
	_, err = io.Copy(w, http.MaxBytesReader(nil, resp.Body, s.fileLimit()))
	if err != nil {
		// Abort an incomplete response so clients cannot mistake it for a complete file.
		panic(http.ErrAbortHandler)
	}
	if public {
		h.tracker.queueGameplay(taskGameplayEvent("media.downloaded", task, task.ID+":"+meta.ID))
	}
}
