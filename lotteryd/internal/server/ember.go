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

func (s *Server) handleScheduledEmber(w http.ResponseWriter, r *http.Request, c *Claims) {
	id, valid := shopPathID(w, r)
	if !valid {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx := app.WithUserUsageBearer(r.Context(), c.UserID, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	switch {
	case r.Method == "GET":
		v, err := s.App.ScheduledEmber(ctx, id, c.UserID, c.Email, c.RegisteredAt)
		if err != nil {
			mapStoreError(w, err)
			return
		}
		ok(w, map[string]any{"activity": v, "server_time": time.Now()})
	case strings.HasSuffix(r.URL.Path, "/exit"):
		cfg, err := s.App.Store.AirdropConfig(ctx, id)
		if err != nil || !cfg.IsEmber() {
			fail(w, 404, 404, "场次不存在")
			return
		}
		if err = s.App.Store.CloseAirdrop(ctx, c.UserID, id); err != nil {
			mapStoreError(w, err)
			return
		}
		ok(w, map[string]bool{"exited": true})
	default:
		attempt := r.Header.Get("Idempotency-Key")
		if attempt != "" && !validAirdropRequestID(attempt) {
			fail(w, 400, 400, "开箱请求编号无效")
			return
		}
		receipt, err := s.App.OpenScheduledEmber(ctx, id, c.UserID, c.Email, c.RegisteredAt, r.URL.Query().Get("version"), attempt)
		if err == app.ErrSettlementDisabled {
			fail(w, 403, 403, "当前环境未开放发奖")
			return
		}
		if err != nil {
			mapStoreError(w, err)
			return
		}
		ok(w, map[string]any{
			"amount_cents": receipt.AmountCents, "paid": receipt.Paid,
			"draw_count": receipt.DrawCount, "wins": receipt.Wins,
			"max_searches_per_user": receipt.MaxSearchesPerUser, "extra_searches_per_user": receipt.ExtraSearchesPerUser, "allow_extra_search": receipt.AllowExtraSearch, "next_entry_cost": receipt.NextEntryCost, "search_blocked_reason": receipt.SearchBlockedReason, "max_wins_per_user": receipt.MaxWinsPerUser,
		})
	}
}
