package relay

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var resultURLPattern = regexp.MustCompile("(?i)https?://[^\\s<>\"'`\\[\\]{}()\\\\]+|^//[^\\s<>\"'`\\[\\]{}()\\\\]+")

// Return saved links, exposing the original result URL only for whitelisted domains.
func (h *RelayHandler) publicResult(task *Task, value any) any {
	links := make(map[string]string, len(task.Files)*3)
	base := ""
	if h.tracker != nil {
		base = strings.TrimRight(h.tracker.downloadBaseURL(), "/")
	}
	for _, file := range task.Files {
		if a, ok := task.VideoArchives[file.ID]; ok {
			// Only the R2 copy can be published, regardless of the provider whitelist.
			if task.CallbackState == CallbackConfirmed && a.URL != "" {
				links[a.URL] = a.URL
				links[a.Source] = a.URL
				if upstream, err := url.Parse(a.Source); err == nil {
					links[upstream.RequestURI()] = a.URL
					links["//"+upstream.Host+upstream.RequestURI()] = a.URL
				}
			}
			continue
		}
		public := formattedDownloadURL(file)
		if public == "" {
			continue
		}
		if base != "" && !file.Direct {
			if parsed, err := url.Parse(public); err == nil {
				public = base + "/downloads/" + task.ID + "/" + downloadFilename(file)
				if parsed.RawQuery != "" {
					public += "?" + parsed.RawQuery
				}
			}
		}
		if !file.Direct {
			links[file.DownloadURL] = public
			links[formattedDownloadURL(file)] = public
			links[public] = public
		}
		if !file.Remote || h.tracker == nil || h.tracker.stager == nil || !safeID(task.ID) || !safeID(file.ID) {
			continue
		}
		f, err := os.Open(filepath.Join(h.tracker.stager.Root, task.ID, file.ID+".remote"))
		if err != nil {
			continue
		}
		mapping, err := readRemoteFile(f)
		f.Close()
		if err != nil {
			continue
		}
		if h.tracker.directUpstreamURL(mapping) {
			public = mapping.URL
		} else if file.Direct {
			public = base + "/downloads/" + task.ID + "/" + downloadFilename(file) + "?token=" + downloadToken(task, file.ID)
		}
		links[file.DownloadURL] = public
		links[formattedDownloadURL(file)] = public
		links[public] = public
		links[mapping.URL] = public
		if upstream, err := url.Parse(mapping.URL); err == nil {
			if origin, err := url.Parse(task.UpstreamURL); err == nil && origin.Scheme == upstream.Scheme && origin.Host == upstream.Host {
				links[upstream.RequestURI()] = public
			}
			links["//"+upstream.Host+upstream.RequestURI()] = public
		}
	}
	if base != "" {
		result := base + "/downloads/" + task.ID + "/result?token=" + h.resultToken(task.ID)
		links[result] = result
	}
	return rewritePublicResult(value, links)
}

func rewritePublicResult(value any, links map[string]string) any {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if resultURLPattern.MatchString(key) {
				delete(v, key)
				continue
			}
			if !opaqueResultValue(key, item) {
				v[key] = rewritePublicResult(item, links)
			}
		}
	case []any:
		for i, item := range v {
			v[i] = rewritePublicResult(item, links)
		}
	case []map[string]any:
		for _, item := range v {
			rewritePublicResult(item, links)
		}
	case []string:
		for i, item := range v {
			v[i] = rewritePublicResult(item, links).(string)
		}
	case []ResultFile:
		for i, file := range v {
			v[i].DownloadURL = rewritePublicResult(file.DownloadURL, links).(string)
		}
	case string:
		if public, ok := links[v]; ok {
			return public
		}
		return resultURLPattern.ReplaceAllStringFunc(v, func(raw string) string {
			address := strings.TrimRight(raw, ".,;!?")
			return links[address] + strings.TrimPrefix(raw, address)
		})
	}
	return value
}

// Base64 signatures may start with //; preserve opaque bytes, never URL-shaped values.
func opaqueResultValue(key string, value any) bool {
	if key != "thoughtSignature" && key != "thought_signature" && key != "b64_json" {
		return false
	}
	s, ok := value.(string)
	return ok && strings.IndexFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("+/=_-", c))
	}) == -1
}
