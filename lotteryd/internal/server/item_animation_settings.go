package server

import (
	"lotteryd/internal/store"
	"net/http"
)

func (s *Server) handleItemAnimationSettings(w http.ResponseWriter, r *http.Request, _ *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPut {
		var body struct {
			IntervalSeconds *int `json:"interval_seconds"`
		}
		if !decodeShopBody(w, r, &body) {
			return
		}
		if body.IntervalSeconds == nil || *body.IntervalSeconds < 0 || *body.IntervalSeconds > 86400 {
			fail(w, 400, 400, "间隔须为 0 至 86400 秒的整数")
			return
		}
		if err := s.App.Store.SaveItemAnimationSettings(r.Context(), store.ItemAnimationSettings{IntervalSeconds: *body.IntervalSeconds}); err != nil {
			internalError(w, err)
			return
		}
	}
	settings, err := s.App.Store.ItemAnimationSettings(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, settings)
}
