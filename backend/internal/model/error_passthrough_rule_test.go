package model

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestErrorPassthroughRuleRegexValidation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		patterns []string
		valid    bool
	}{
		{"regex only", []string{`(?i)\b[a-z0-9-]+\.example\.com\b`}, true},
		{"syntax error", []string{`[`}, false},
		{"unsupported lookahead", []string{`foo(?!bar)`}, false},
		{"empty", []string{" "}, false},
		{"too long", []string{strings.Repeat("a", 2049)}, false},
		{"too many", strings.Split(strings.Repeat("x,", 20)+"x", ","), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rule := &ErrorPassthroughRule{Name: "test", MatchMode: MatchModeAny, RegexPatterns: tc.patterns, PassthroughCode: true, PassthroughBody: true}
			err := rule.Validate()
			if tc.valid {
				require.NoError(t, err)
			} else {
				var validation *ValidationError
				require.ErrorAs(t, err, &validation)
				require.Equal(t, "regex_patterns", validation.Field)
			}
		})
	}
}

func TestAllPlatformsIncludesEveryConcretePlatform(t *testing.T) {
	require.ElementsMatch(t, []string{
		"anthropic",
		"openai",
		"gemini",
		"antigravity",
		"grok",
		"kimi",
		"zhipu",
		"deepseek",
		"minimax",
		"opencode_go",
		"typesafe",
		"command_code",
		"cline",
		"ollama_cloud",
	}, AllPlatforms())
}
