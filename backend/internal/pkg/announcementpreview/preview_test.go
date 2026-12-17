package announcementpreview

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtract(t *testing.T) {
	tests := []struct {
		name, body, cover, summary string
	}{
		{"plain", "  现在可用！\n第二行   A & B", "", "现在可用！ 第二行 A & B"},
		{"markdown", "# **更新**\n\n请阅读[帮助](/guide)与 *说明*。\n\n![照片](/one.jpg \"Title\") ![](/two.png)", "/one.jpg", "更新 请阅读帮助与 说明。"},
		{"html first", "<div><img src='/cover.png?a=1&amp;b=2'>公告<strong>重点</strong><br>详情</div>\n\n![](/later.jpg)", "/cover.png?a=1&b=2", "公告重点 详情"},
		{"reference", "[![图片][cover]](/help)\n\n[cover]: https://example.org/image.jpg\n\n- 首项\n- 次项", "https://example.org/image.jpg", "首项 次项"},
		{"code and links", "```md\n![](/example.png)\n```\n\n`ignored` https://example.com\n\n> 引用\n\n![](/real.png)", "/real.png", "引用"},
		{"unsafe", "<script>alert(1)</script>\n\n<img src='javascript:bad'> <img src='data:image/png;base64,zzz'>", "", ""},
		{"image only", "![替代文本](/banner.webp)", "/banner.webp", ""},
		{"unicode", strings.Repeat("汉", 200) + "\n\n![](/last.png)", "/last.png", strings.Repeat("汉", 160)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cover, summary := Extract(tc.body)
			require.Equal(t, tc.cover, cover)
			require.Equal(t, tc.summary, summary)
		})
	}
}
