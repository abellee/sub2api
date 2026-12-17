package relay

import (
	"mediad/internal/config"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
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
	idx := h.store.upstream
	if idx == nil {
		writeError(w, 503, "storage_unavailable", "上游链接记录暂时无法读取")
		return
	}
	indexing := idx.indexing.Load()
	domains, refs, err := idx.page(r.Context(), domain, (page-1)*size, size)
	if err != nil {
		writeError(w, 503, "storage_unavailable", "上游链接记录暂时无法读取")
		return
	}
	for _, name := range h.Settings.Active().UpstreamLinkWhitelist {
		if domains[name] == nil {
			domains[name] = &upstreamDomain{Domain: name}
		}
		domains[name].Whitelisted = true
	}
	total := 0
	if group := domains[domain]; group != nil {
		total = group.Count
	}
	links := resolveUpstreamLinks(domain, refs, h.tracker.remoteMapping)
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
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"domains": groups, "links": links, "indexing": indexing, "incomplete": idx.incomplete.Load(), "domain": domain, "total": total, "page": page, "page_size": size})
}

func resolveUpstreamLinks(domain string, refs []upstreamLink, read func(string, string) (remoteFile, error)) []upstreamLink {
	links := refs[:0]
	for _, link := range refs {
		mapping, err := read(link.TaskID, link.FileID)
		if err != nil {
			continue
		}
		// Deletion or replacement may have raced the index snapshot.
		u, _ := url.Parse(mapping.URL)
		if config.UpstreamMainDomain(u.Hostname()) != domain {
			continue
		}
		link.URL = mapping.URL
		links = append(links, link)
	}
	return links
}
