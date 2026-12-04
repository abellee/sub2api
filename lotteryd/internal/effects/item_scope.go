package effects

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

type ItemUsageScope struct {
	Models       []string `json:"models,omitempty"`
	RequestTypes []string `json:"request_types,omitempty"`
	BillingModes []string `json:"billing_modes,omitempty"`
	GroupIDs     []int64  `json:"group_ids,omitempty"`
}

func (s ItemUsageScope) Validate() error {
	invalid := errors.New("道具使用范围无效")
	if len(s.Models) > 200 || len(s.RequestTypes) > 5 || len(s.BillingModes) > 5 || len(s.GroupIDs) > 1000 {
		return invalid
	}
	for _, list := range [][]string{s.Models, s.RequestTypes, s.BillingModes} {
		seen := map[string]bool{}
		for _, v := range list {
			if strings.TrimSpace(v) != v || v == "" || len(v) > 200 || seen[v] {
				return invalid
			}
			seen[v] = true
		}
	}
	for _, v := range s.RequestTypes {
		if !slices.Contains([]string{"ws_v2", "live", "stream", "sync", "cyber"}, v) {
			return invalid
		}
	}
	for _, v := range s.BillingModes {
		if !slices.Contains([]string{"token", "per_request", "image", "video", "content_safety"}, v) {
			return invalid
		}
	}
	seen := map[int64]bool{}
	for _, id := range s.GroupIDs {
		if id <= 0 || id > 9007199254740991 || seen[id] {
			return invalid
		}
		seen[id] = true
	}
	return nil
}

// Missing facts cannot satisfy a restriction. Empty dimensions mean unrestricted.
func (s ItemUsageScope) Matches(data map[string]string) bool {
	if len(s.Models) > 0 && !slices.Contains(s.Models, data["model"]) {
		return false
	}
	if len(s.RequestTypes) > 0 && !slices.Contains(s.RequestTypes, data["request_type"]) {
		return false
	}
	if len(s.BillingModes) > 0 && !slices.Contains(s.BillingModes, data["billing_mode"]) {
		return false
	}
	if len(s.GroupIDs) > 0 {
		id, err := strconv.ParseInt(data["group_id"], 10, 64)
		if err != nil || !slices.Contains(s.GroupIDs, id) {
			return false
		}
	}
	return true
}
