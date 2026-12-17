// Package announcementpreview extracts card data when an announcement is saved.
package announcementpreview

import (
	"bytes"
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	renderer "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
)

const summaryLength = 160

// Preserve inline HTML (including <img>) for the local parser only.
// The intermediate HTML is never stored, served or executed.
var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(renderer.WithUnsafe()),
)

// Extract returns the first image URL and a plain-text excerpt in reading order.
func Extract(content string) (coverURL, summary string) {
	var rendered bytes.Buffer
	if err := markdown.Convert([]byte(content), &rendered); err != nil {
		return "", ""
	}
	document, err := html.Parse(&rendered)
	if err != nil {
		return "", ""
	}

	var text strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
			return
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "head", "script", "style", "template", "noscript", "iframe", "svg",
				"video", "audio", "object", "pre", "code", "canvas", "math":
				text.WriteByte(' ')
				return
			case "img":
				if coverURL == "" {
					coverURL = imageURL(n)
				}
				text.WriteByte(' ')
				return
			case "a":
				// Suppress auto-links while keeping the label of a named link.
				if child := n.FirstChild; child != nil && child == n.LastChild && child.Type == html.TextNode {
					label := strings.ToLower(strings.TrimSpace(child.Data))
					if strings.HasPrefix(label, "https://") || strings.HasPrefix(label, "http://") || strings.HasPrefix(label, "www.") {
						text.WriteByte(' ')
						return
					}
				}
			case "br", "hr", "p", "div", "li", "tr", "td", "th", "blockquote", "section",
				"h1", "h2", "h3", "h4", "h5", "h6":
				text.WriteByte(' ')
				defer text.WriteByte(' ')
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(document)
	excerpt := []rune(strings.Join(strings.Fields(text.String()), " "))
	if len(excerpt) > summaryLength {
		excerpt = excerpt[:summaryLength]
	}
	return coverURL, strings.TrimSpace(string(excerpt))
}

func imageURL(n *html.Node) string {
	for _, attr := range n.Attr {
		if attr.Key != "src" {
			continue
		}
		src := strings.TrimSpace(attr.Val)
		u, err := url.Parse(src)
		if err == nil && (u.Scheme == "" || u.Scheme == "https" || u.Scheme == "http") {
			return src
		}
	}
	return ""
}
