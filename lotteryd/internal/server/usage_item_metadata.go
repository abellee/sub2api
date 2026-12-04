package server

import (
	"net/http"
)

func (s *Server) handleUsageItemMetadata(w http.ResponseWriter, r *http.Request, _ *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if !decodeShopBody(w, r, &body) {
		return
	}
	if len(body.IDs) > 1000 {
		fail(w, 400, 400, "too many item IDs")
		return
	}
	for _, id := range body.IDs {
		if id <= 0 {
			fail(w, 400, 400, "invalid item ID")
			return
		}
	}
	items, err := s.App.Store.UsageItemMetadata(r.Context(), body.IDs)
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, map[string]any{"items": items})
}
