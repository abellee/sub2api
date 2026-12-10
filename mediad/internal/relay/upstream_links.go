package relay

import (
	"cmp"
	"errors"
	"io/fs"
	"mediad/internal/config"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (t *Tracker) directUpstreamURL(file remoteFile) bool {
	if t.runtimeSettings == nil || len(file.Header) > 0 {
		return false
	}
	u, _ := url.Parse(file.URL) // readRemoteFile validated the stored mapping.
	return slices.Contains(t.runtimeSettings.Active().UpstreamLinkWhitelist, config.UpstreamMainDomain(u.Hostname()))
}

func (t *Tracker) remoteMapping(taskID, fileID string) (remoteFile, error) {
	f, err := os.Open(filepath.Join(t.stager.Root, taskID, fileID+".remote"))
	if err != nil {
		return remoteFile{}, err
	}
	defer f.Close()
	return readRemoteFile(f)
}

type upstreamDomain struct {
	Domain      string    `json:"domain"`
	Count       int       `json:"count"`
	Whitelisted bool      `json:"whitelisted"`
	LastSeenAt  time.Time `json:"last_seen_at,omitempty"`
}

type upstreamLink struct {
	URL        string    `json:"url"`
	TaskID     string    `json:"task_id"`
	FileID     string    `json:"file_id"`
	RecordedAt time.Time `json:"recorded_at"`
}

func compareUpstreamLinks(a, b upstreamLink) int {
	if order := b.RecordedAt.Compare(a.RecordedAt); order != 0 {
		return order
	}
	return cmp.Compare(a.TaskID+a.FileID, b.TaskID+b.FileID)
}

func (h *ManagementHandler) handleUpstreamWhitelist(w http.ResponseWriter, r *http.Request) {
	h.tracker.settingsMu.Lock()
	defer h.tracker.settingsMu.Unlock()
	if r.Method == http.MethodPut {
		var body struct {
			Domain  string `json:"domain"`
			Allowed *bool  `json:"allowed"`
		}
		if err := decodeJSONBody(w, r, &body, 4096); err != nil || body.Allowed == nil {
			writeError(w, 400, "bad_request", "请提供域名及白名单状态")
			return
		}
		domain, err := config.NormalizeUpstreamDomain(body.Domain)
		if err != nil {
			writeError(w, 400, "bad_request", err.Error())
			return
		}
		next := h.Settings.Desired()
		next.UpstreamLinkWhitelist = slices.Clone(next.UpstreamLinkWhitelist)
		if *body.Allowed && !slices.Contains(next.UpstreamLinkWhitelist, domain) {
			next.UpstreamLinkWhitelist = append(next.UpstreamLinkWhitelist, domain)
		} else if !*body.Allowed {
			next.UpstreamLinkWhitelist = slices.DeleteFunc(next.UpstreamLinkWhitelist, func(s string) bool { return s == domain })
		}
		if err := h.Settings.Update(next); err != nil {
			writeError(w, 400, "config_rejected", err.Error())
			return
		}
	}
	writeJSON(w, 200, map[string]any{"domains": h.Settings.Active().UpstreamLinkWhitelist})
}

// Inspect private mappings only on an administrator's request; never fetch provider URLs here.
func (h *ManagementHandler) handleUpstreamLinks(w http.ResponseWriter, r *http.Request) {
	page, size := 1, 10
	for key, dest := range map[string]*int{"page": &page, "page_size": &size} {
		if raw := r.URL.Query().Get(key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || (key == "page_size" && n > 100) || n > 1000000 {
				writeError(w, 400, "bad_request", "分页参数不正确")
				return
			}
			*dest = n
		}
	}
	domain := r.URL.Query().Get("domain")
	if domain != "" {
		var err error
		domain, err = config.NormalizeUpstreamDomain(domain)
		if err != nil {
			writeError(w, 400, "bad_request", err.Error())
			return
		}
	}
	domains := map[string]*upstreamDomain{}
	for _, name := range h.Settings.Active().UpstreamLinkWhitelist {
		domains[name] = &upstreamDomain{Domain: name, Whitelisted: true}
	}
	links := []upstreamLink{}
	total, limit := 0, page*size
	stager := h.tracker.stager
	if stager != nil {
		err := filepath.WalkDir(stager.Root, func(path string, entry fs.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil // Concurrent user deletion can remove a mapping during this read.
			}
			if err != nil {
				return err
			}
			if err := r.Context().Err(); err != nil {
				return err
			}
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !strings.HasSuffix(entry.Name(), ".remote") {
				return nil
			}
			taskID, fileID := filepath.Base(filepath.Dir(path)), strings.TrimSuffix(entry.Name(), ".remote")
			if !safeID(taskID) || !validFileID(fileID) {
				return nil
			}
			mapping, err := h.tracker.remoteMapping(taskID, fileID)
			if err != nil {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return nil
			}
			u, _ := url.Parse(mapping.URL)
			name := config.UpstreamMainDomain(u.Hostname())
			if domains[name] == nil {
				domains[name] = &upstreamDomain{Domain: name}
			}
			group := domains[name]
			group.Count++
			if info.ModTime().After(group.LastSeenAt) {
				group.LastSeenAt = info.ModTime()
			}
			if domain != "" && name == domain {
				total++
				link := upstreamLink{URL: mapping.URL, TaskID: taskID, FileID: fileID, RecordedAt: info.ModTime()}
				index, _ := slices.BinarySearchFunc(links, link, compareUpstreamLinks)
				if index < limit {
					// Keep only the requested page and its predecessors, not every saved URL.
					links = slices.Insert(links, index, link)
					if len(links) > limit {
						links = links[:limit]
					}
				}
			}
			return nil
		})
		if err != nil {
			writeError(w, 503, "storage_unavailable", "上游链接记录暂时无法读取")
			return
		}
	}
	groups := make([]*upstreamDomain, 0, len(domains))
	for _, group := range domains {
		groups = append(groups, group)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Count != groups[j].Count {
			return groups[i].Count > groups[j].Count
		}
		return groups[i].Domain < groups[j].Domain
	})
	start := min((page-1)*size, len(links))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"domains": groups, "links": links[start:], "domain": domain, "total": total, "page": page, "page_size": size})
}
