package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/appcatalog"
	"golang.org/x/mod/semver"
)

type catalogSource struct{ Kind, Address string }
type catalogAsset struct {
	Slot, Label, Name, URL, Version, Revision, Digest, ETag string
	Size                                                    int64
}

var installerName = regexp.MustCompile(`(?i)\.(exe|msi|msix|msixbundle|dmg|pkg|deb|rpm|appimage|apk|zip|tar\.gz|tar\.xz|7z)$`)
var githubRepoPath = regexp.MustCompile(`^/([\w.-]+/[\w.-]+)(?:/|$)`)
var antigravityURL = regexp.MustCompile(`https://storage\.googleapis\.com/antigravity-public/antigravity-hub/([0-9.]+)-([0-9]+)/(darwin|windows|linux)-(arm|x64)/(Antigravity[\w.-]*\.(?:exe|dmg|deb))`)
var claudeMac = regexp.MustCompile(`^https://downloads\.claude\.ai/releases/darwin/universal/([0-9.]+)/Claude-([a-f0-9]+)\.zip$`)

func detectCatalogSource(app appcatalog.App) catalogSource {
	for _, raw := range []string{app.OfficialURL, app.DownloadPageURL, app.GitHubURL} {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		switch host {
		case "antigravity.google":
			return catalogSource{Kind: "antigravity"}
		case "openai.com", "chatgpt.com", "developers.openai.com", "learn.chatgpt.com", "persistent.oaistatic.com":
			if strings.Contains(strings.ToLower(u.Path), "codex") {
				return catalogSource{Kind: "codex"}
			}
		case "claude.com", "claude.ai", "downloads.claude.ai", "code.claude.com":
			if strings.Contains(u.Path, "download") || strings.Contains(u.Path, "desktop") || host == "downloads.claude.ai" {
				return catalogSource{Kind: "claude"}
			}
		case "github.com":
			if m := githubRepoPath.FindStringSubmatch(u.Path); m != nil && !strings.Contains(m[1], "..") {
				return catalogSource{"github", strings.TrimSuffix(m[1], ".git")}
			}
		}
	}
	if u, err := url.Parse(app.DownloadPageURL); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && installerName.MatchString(u.Path) {
		return catalogSource{"direct", app.DownloadPageURL}
	}
	return catalogSource{}
}

func (s *AppCatalogService) catalogRequest(ctx context.Context, method, address, etag string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.User != nil {
		return nil, errors.New("无效的下载地址")
	}
	req.Header.Set("User-Agent", "TokenFree-AppCatalog/1")
	req.Header.Set("Accept-Encoding", "identity")
	if etag != "" && !strings.HasPrefix(etag, "W/") {
		req.Header.Set("If-Match", etag)
	}
	resp, err := s.updates.Do(req)
	if err != nil {
		return nil, errors.New("无法连接更新源")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("更新源返回 HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (s *AppCatalogService) metadata(ctx context.Context, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := s.catalogRequest(ctx, http.MethodGet, address, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func (s *AppCatalogService) directAsset(ctx context.Context, a catalogAsset) (catalogAsset, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := s.catalogRequest(ctx, http.MethodHead, a.URL, "")
	if err != nil {
		return a, err
	}
	defer resp.Body.Close()
	a.Size = resp.ContentLength
	a.ETag = resp.Header.Get("ETag")
	if modified, err := http.ParseTime(resp.Header.Get("Last-Modified")); err == nil {
		a.Revision = modified.UTC().Format(time.RFC3339)
		a.Version = a.Revision[:10]
	} else if a.ETag != "" {
		a.Revision = a.ETag
		a.Version = fmt.Sprintf("%x", sha256.Sum256([]byte(a.ETag)))[:10]
	} else {
		return a, errors.New("下载源未提供版本标识")
	}
	return a, nil
}

func (s *AppCatalogService) discoverAssets(ctx context.Context, source catalogSource) ([]catalogAsset, error) {
	var assets []catalogAsset
	var failures []error
	switch source.Kind {
	case "github":
		data, err := s.metadata(ctx, "https://api.github.com/repos/"+source.Address+"/releases/latest")
		if err != nil {
			return nil, err
		}
		var rel struct {
			Tag    string `json:"tag_name"`
			Assets []struct {
				Name, Digest string
				Size         int64
				URL          string `json:"browser_download_url"`
			}
		}
		if json.Unmarshal(data, &rel) != nil || rel.Tag == "" {
			return nil, errors.New("无法读取 GitHub 正式版本")
		}
		for _, a := range rel.Assets {
			if !installerName.MatchString(a.Name) || !strings.HasPrefix(a.URL, "https://github.com/") || a.Size <= 0 {
				continue
			}
			file := strings.Replace(a.Name, rel.Tag, "", 1)
			if v := strings.TrimPrefix(rel.Tag, "v"); file == a.Name && strings.Contains(v, ".") {
				file = strings.Replace(file, v, "", 1)
			}
			slot := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ToLower(file))))[:20]
			assets = append(assets, catalogAsset{Slot: slot, Label: a.Name, Name: a.Name, URL: a.URL, Version: rel.Tag, Size: a.Size, Digest: a.Digest})
		}
		if len(assets) == 0 {
			return nil, fmt.Errorf("%s 暂无可下载的安装包", rel.Tag)
		}
	case "direct":
		u, _ := url.Parse(source.Address)
		name := path.Base(u.Path)
		a, err := s.directAsset(ctx, catalogAsset{Slot: "direct", Label: name, Name: name, URL: source.Address})
		if err != nil {
			return nil, err
		}
		assets = append(assets, a)
	case "antigravity":
		data, err := s.metadata(ctx, "https://antigravity.google/download/")
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, m := range antigravityURL.FindAllStringSubmatch(string(data), -1) {
			slot := m[3] + "-" + m[4]
			if seen[slot] {
				continue
			}
			seen[slot] = true
			label := map[string]string{"darwin": "macOS", "windows": "Windows", "linux": "Linux"}[m[3]] + " " + map[string]string{"arm": "ARM64", "x64": "x64"}[m[4]]
			assets = append(assets, catalogAsset{Slot: slot, Label: label, Name: m[5], URL: m[0], Version: m[1]})
		}
	case "claude":
		data, err := s.metadata(ctx, "https://downloads.claude.ai/releases/darwin/universal/RELEASES.json")
		if err != nil {
			return nil, err
		}
		var feed struct {
			CurrentRelease string
			Releases       []struct{ UpdateTo struct{ URL string } }
		}
		if json.Unmarshal(data, &feed) != nil {
			return nil, errors.New("无法读取 Claude 版本")
		}
		for _, r := range feed.Releases {
			m := claudeMac.FindStringSubmatch(r.UpdateTo.URL)
			if m == nil || m[1] != feed.CurrentRelease {
				continue
			}
			for _, p := range []struct{ slot, label, folder, ext string }{
				{"win-x64", "Windows x64", "win32/x64", "msix"}, {"win-arm64", "Windows ARM64", "win32/arm64", "msix"}, {"mac", "macOS", "darwin/universal", "dmg"},
			} {
				address := "https://downloads.claude.ai/releases/" + p.folder + "/" + m[1] + "/Claude-" + m[2] + "." + p.ext
				assets = append(assets, catalogAsset{Slot: p.slot, Label: p.label, Name: "Claude-" + p.slot + "." + p.ext, URL: address, Version: m[1]})
			}
			break
		}
		if len(assets) == 0 {
			failures = append(failures, errors.New("未找到 Claude 桌面版安装包"))
		}
		const apt = "https://downloads.claude.ai/claude-desktop/apt/stable/"
		for _, arch := range []string{"amd64", "arm64"} {
			data, err := s.metadata(ctx, apt+"dists/stable/main/binary-"+arch+"/Packages")
			if err != nil {
				failures = append(failures, fmt.Errorf("Linux %s: %w", arch, err))
				continue
			}
			var latest catalogAsset
			for _, entry := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n\n") {
				fields := map[string]string{}
				for _, line := range strings.Split(entry, "\n") {
					if k, v, ok := strings.Cut(line, ": "); ok {
						fields[k] = v
					}
				}
				version := fields["Version"]
				file := fields["Filename"]
				size, _ := strconv.ParseInt(fields["Size"], 10, 64)
				if fields["Package"] != "claude-desktop" || fields["Architecture"] != arch || !strings.HasPrefix(file, "pool/") || size <= 0 || fields["SHA256"] == "" || semver.Compare("v"+version, "v"+latest.Version) <= 0 {
					continue
				}
				latest = catalogAsset{Slot: "linux-" + arch, Label: "Linux " + strings.Replace(arch, "amd64", "x64", 1), Name: path.Base(file), URL: apt + file, Version: version, Digest: "sha256:" + fields["SHA256"], Size: size}
			}
			if latest.Version != "" {
				assets = append(assets, latest)
			} else {
				failures = append(failures, fmt.Errorf("未找到 Linux %s 安装包", arch))
			}
		}
	case "codex":
		const base = "https://persistent.oaistatic.com/codex-app-prod/"
		for _, arch := range []string{"x64", "arm64"} {
			name := "ChatGPT-" + arch + ".msix"
			a, err := s.directAsset(ctx, catalogAsset{Slot: "win-" + arch, Label: "Windows " + arch, Name: name, URL: base + name})
			if err != nil {
				failures = append(failures, fmt.Errorf("Windows %s: %w", arch, err))
				continue
			}
			assets = append(assets, a)
		}
		data, err := s.metadata(ctx, base+"appcast.xml")
		var feed struct {
			Items []struct {
				Version string `xml:"shortVersionString"`
				Package struct {
					URL  string `xml:"url,attr"`
					Size int64  `xml:"length,attr"`
				} `xml:"enclosure"`
			} `xml:"channel>item"`
		}
		if err != nil || xml.Unmarshal(data, &feed) != nil || len(feed.Items) == 0 || !strings.HasPrefix(feed.Items[0].Package.URL, base) {
			failures = append(failures, errors.New("无法读取 Codex macOS 版本"))
		} else {
			item := feed.Items[0]
			assets = append(assets, catalogAsset{Slot: "mac-arm64", Label: "macOS ARM64", Name: "Codex-mac-arm64.zip", URL: item.Package.URL, Version: item.Version, Size: item.Package.Size})
		}
	}
	if len(assets) == 0 && len(failures) == 0 {
		return nil, errors.New("未识别到可用安装包")
	}
	return assets, errors.Join(failures...)
}

func (a catalogAsset) newerThan(old catalogFile) bool {
	if old.UploadID == "" {
		return true
	}
	if a.Revision != "" {
		if _, err := time.Parse(time.RFC3339, a.Revision); err == nil && strings.HasSuffix(old.Revision, "Z") {
			return a.Revision > old.Revision
		}
		return a.Revision != old.Revision
	}
	v, prev := "v"+strings.TrimPrefix(a.Version, "v"), "v"+strings.TrimPrefix(old.Version, "v")
	if semver.IsValid(v) && semver.IsValid(prev) {
		return semver.Compare(v, prev) > 0
	}
	return a.Version != old.Version
}
