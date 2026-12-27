package service

import (
	"strconv"
	"strings"
)

// Gemini 3 and newer meter Google Search grounding per query.
// See https://ai.google.dev/gemini-api/docs/google-search#pricing.
func geminiPerQueryGrounding(model string) bool {
	model = strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndexByte(model, '/'); i >= 0 {
		model = model[i+1:]
	}
	version, ok := strings.CutPrefix(model, "gemini-")
	end := strings.IndexAny(version, ".-")
	if !ok || end < 0 {
		return false
	}
	major, err := strconv.Atoi(version[:end])
	return err == nil && major >= 3
}
