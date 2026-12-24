package server

import (
	"encoding/json"
	"errors"
	"io"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"net/http"
	"slices"
	"strings"
	"time"
)

func (s *Server) registerAirdrops(mux *http.ServeMux) {
	mux.Handle("GET /v1/admin/embers", s.requireAdmin(s.handleAdminAirdrops))
	mux.Handle("POST /v1/admin/embers", s.requireAdmin(s.handleSaveAirdrop))
	mux.Handle("PUT /v1/admin/embers/{id}", s.requireAdmin(s.handleSaveAirdrop))
	mux.Handle("DELETE /v1/admin/embers/{id}", s.requireAdmin(s.handleDeleteAirdrop))
	mux.Handle("GET /v1/embers/{id}", s.requireUser(s.handleScheduledEmber))
	mux.Handle("POST /v1/embers/{id}/open", s.requireUser(s.handleScheduledEmber))
	mux.Handle("POST /v1/embers/{id}/exit", s.requireUser(s.handleScheduledEmber))
	mux.Handle("GET /v1/admin/airdrops", s.requireAdmin(s.handleAdminAirdrops))
	mux.Handle("GET /v1/admin/airdrops/{id}/grants", s.requireAdmin(s.handleItemGrantRecords))
	mux.Handle("GET /v1/admin/airdrops/{id}/participants", s.requireAdmin(s.handleAirdropParticipants))
	mux.Handle("GET /v1/admin/embers/{id}/participants", s.requireAdmin(s.handleEmberParticipants))
	mux.Handle("POST /v1/admin/airdrops", s.requireAdmin(s.handleSaveAirdrop))
	mux.Handle("PUT /v1/admin/airdrops/{id}", s.requireAdmin(s.handleSaveAirdrop))
	mux.Handle("DELETE /v1/admin/airdrops/{id}", s.requireAdmin(s.handleDeleteAirdrop))
	mux.Handle("GET /v1/airdrops", s.requireUser(s.handleActiveAirdrops))
	mux.Handle("POST /v1/airdrops/{id}/claim", s.requireUser(s.handleLegacyAirdropClaim))
}
func (s *Server) handleAdminAirdrops(w http.ResponseWriter, r *http.Request, _ *Claims) {
	list, err := s.App.Store.ListAdminAirdrops(r.Context())
	if err != nil {
		shopError(w, err)
		return
	}
	ember := r.URL.Path == "/v1/admin/embers"
	list = slices.DeleteFunc(list, func(a store.AdminAirdrop) bool { return a.IsEmber() != ember })
	if ember {
		ok(w, map[string]any{"embers": list})
		return
	}
	ok(w, map[string]any{"airdrops": list})
}
func (s *Server) handleSaveAirdrop(w http.ResponseWriter, r *http.Request, _ *Claims) {
	var c lottery.AirdropConfig
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, 400, "空投配置格式无效")
		return
	}
	if c.IsEmber() != strings.HasPrefix(r.URL.Path, "/v1/admin/embers") {
		fail(w, 400, 400, "活动类型不匹配")
		return
	}
	if r.Method == "PUT" {
		id, err := pathID(r)
		if err != nil {
			fail(w, 400, 400, "invalid id")
			return
		}
		c.ID = id
	} else {
		c.ID = 0
	}
	saved, err := s.App.Store.SaveAirdrop(r.Context(), c)
	if err != nil {
		shopError(w, err)
		return
	}
	s.wsHub.Wake()
	if saved.Enabled && len(saved.NotifyPreview) > 0 {
		select {
		case s.airdropNotifyWake <- struct{}{}:
		default:
		}
	}
	ok(w, saved)
}
func (s *Server) handleDeleteAirdrop(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, 400, 400, "invalid id")
		return
	}
	if err = s.App.Store.DeleteCampaign(r.Context(), id, strings.HasPrefix(r.URL.Path, "/v1/admin/embers/")); err != nil {
		shopError(w, err)
		return
	}
	s.wsHub.Wake()
	ok(w, map[string]bool{"deleted": true})
}
func (s *Server) handleActiveAirdrops(w http.ResponseWriter, r *http.Request, c *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.App.Store.SyncAirdrops(r.Context(), time.Now()); err != nil {
		shopError(w, err)
		return
	}
	list, err := s.App.ActiveAirdrops(r.Context(), c.UserID, c.Email, c.RegisteredAt, r.URL.Query().Get("include_upcoming") == "true")
	if err != nil {
		shopError(w, err)
		return
	}
	list = slices.DeleteFunc(list, func(a store.AirdropRun) bool { return a.Config.IsEmber() })
	ok(w, map[string]any{"airdrops": list, "server_time": time.Now().UTC()})
}
func (s *Server) handleClaimAirdrop(w http.ResponseWriter, r *http.Request, c *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	if s.App.Cfg.DisableSettlement {
		fail(w, 403, 403, "当前环境不允许领取空投")
		return
	}
	id, err := pathID(r)
	if err != nil {
		fail(w, 400, 400, "invalid id")
		return
	}
	attemptID := r.Header.Get("Idempotency-Key")
	if len(attemptID) > 128 {
		fail(w, 400, 400, "开箱请求编号无效")
		return
	}
	for _, ch := range attemptID {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			fail(w, 400, 400, "开箱请求编号无效")
			return
		}
	}
	result, err := s.App.ClaimAirdrop(r.Context(), c.UserID, id, c.Email, c.RegisteredAt, attemptID)
	if err != nil {
		for _, problem := range []struct {
			err     error
			message string
		}{
			{store.ErrInsufficientPoints, "积分不足，未扣除积分，请补充后再搜寻"},
			{store.ErrInsufficientItem, "道具不足，未扣除道具，请补充后再搜寻"},
			{store.ErrAirdropSearchLimit, store.ErrAirdropSearchLimit.Error()},
			{store.ErrAirdropSearchRequired, store.ErrAirdropSearchRequired.Error()},
			{store.ErrNotEligible, "未满足本次空投的参与条件"},
			{store.ErrNotVisible, "本次空投不对当前用户开放"},
			{store.ErrRepeatJoin, "您已参与过该系列，不能重复领取空投"},
			{store.ErrRepeatWin, "您已在该系列中奖，不能再领取空投"},
			{store.ErrActivityFull, "本次空投参与人数已满"},
		} {
			if errors.Is(err, problem.err) {
				fail(w, http.StatusConflict, 409, problem.message)
				return
			}
		}
		if errors.Is(err, store.ErrNotJoinable) {
			fail(w, http.StatusConflict, 409, "本次空投资源暂不可领取")
			return
		}
		mapStoreError(w, err)
		return
	}
	s.wsHub.Wake()
	ok(w, result)
}

func (s *Server) handleAirdropParticipation(w http.ResponseWriter, r *http.Request, c *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	id, err := pathID(r)
	if err != nil {
		fail(w, 400, 400, "空投编号无效")
		return
	}
	switch r.URL.Query().Get("stage") {
	case "enter":
		requestID := r.Header.Get("Idempotency-Key")
		if !validAirdropRequestID(requestID) || requestID == "" {
			fail(w, 400, 400, "缺少或无效的入场请求编号")
			return
		}
		entered, err := s.App.EnterAirdrop(r.Context(), c.UserID, id, c.Email, c.RegisteredAt, requestID)
		if err != nil {
			if errors.Is(err, store.ErrAirdropEntryEnded) {
				fail(w, 409, 409, err.Error())
				return
			}
			if errors.Is(err, store.ErrInsufficientItem) {
				fail(w, 409, 409, "入场所需道具不足，未扣除任何道具")
				return
			}
			mapStoreError(w, err)
			return
		}
		s.wsHub.Wake()
		ok(w, entered)
	case "close":
		if err = s.App.Store.CloseAirdrop(r.Context(), c.UserID, id); err != nil {
			mapStoreError(w, err)
			return
		}
		s.wsHub.Wake()
		ok(w, map[string]any{"closed": true})
	case "decline", "postpone":
		if err = s.App.Store.DeclineAirdrop(r.Context(), c.UserID, id); err != nil {
			mapStoreError(w, err)
			return
		}
		s.wsHub.Wake()
		ok(w, map[string]any{"minimized": true})
	case "", "open":
		if r.Header.Get("Idempotency-Key") == "" {
			fail(w, 400, 400, "缺少开箱请求编号")
			return
		}
		s.handleClaimAirdrop(w, r, c)
	default:
		fail(w, 400, 400, "不支持的空投操作")
	}
}

// Keep the old address as a compatibility alias; new clients use participation.
func (s *Server) handleLegacyAirdropClaim(w http.ResponseWriter, r *http.Request, c *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, 400, 400, "空投编号无效")
		return
	}
	receipt, err := s.App.Store.AirdropReceipt(r.Context(), c.UserID, id)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	if receipt == nil {
		if _, err = s.App.EnterAirdrop(r.Context(), c.UserID, id, c.Email, c.RegisteredAt); err != nil {
			mapStoreError(w, err)
			return
		}
	}
	s.handleClaimAirdrop(w, r, c)
}

func validAirdropRequestID(value string) bool {
	if len(value) > 128 {
		return false
	}
	for _, ch := range value {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}
