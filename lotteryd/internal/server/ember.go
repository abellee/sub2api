package server

import (
	"lotteryd/internal/app"
	"lotteryd/internal/lottery"
	"net/http"
	"strings"
	"time"
)

func (s *Server) handlePreviewEmber(w http.ResponseWriter, r *http.Request, claims *Claims) {
	var req struct {
		Conditions []lottery.ConditionDef `json:"conditions"`
		Match      string                 `json:"condition_match"`
	}
	if !decodeShopBody(w, r, &req) {
		return
	}
	a := &lottery.Activity{Conditions: req.Conditions, ConditionMatch: req.Match}
	if err := a.ValidateConditions(); err != nil {
		fail(w, 400, 400, err.Error())
		return
	}
	for _, c := range req.Conditions {
		if c.WindowDays > 3650 {
			fail(w, 400, 400, "统计天数超过预览范围")
			return
		}
	}
	ctx := app.WithUserUsageBearer(r.Context(), claims.UserID, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	result, err := s.App.PreviewEmber(ctx, a, claims.UserID, claims.Email, claims.RegisteredAt)
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, result)
}

func (s *Server) handleEmberInvitation(w http.ResponseWriter, r *http.Request, claims *Claims) {
	id, valid := shopPathID(w, r)
	if !valid {
		return
	}
	v, err := s.App.EmberInvitation(r.Context(), id, claims.UserID, claims.Email, claims.Role, claims.RegisteredAt)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	ok(w, map[string]any{"activity": v, "server_time": time.Now()})
}

func (s *Server) handleEmberExit(w http.ResponseWriter, r *http.Request, claims *Claims) {
	id, valid := shopPathID(w, r)
	if !valid {
		return
	}
	if err := s.App.Store.ExitEmber(id, claims.UserID, claims.Email); err != nil {
		mapStoreError(w, err)
		return
	}
	ok(w, map[string]bool{"exited": true})
}
