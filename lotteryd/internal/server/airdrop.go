package server

import (
	"encoding/json"
	"errors"
	"io"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"net/http"
	"time"
)

func (s *Server) registerAirdrops(mux *http.ServeMux) {
	mux.Handle("GET /v1/admin/airdrops", s.requireAdmin(s.handleAdminAirdrops))
	mux.Handle("POST /v1/admin/airdrops", s.requireAdmin(s.handleSaveAirdrop))
	mux.Handle("PUT /v1/admin/airdrops/{id}", s.requireAdmin(s.handleSaveAirdrop))
	mux.Handle("DELETE /v1/admin/airdrops/{id}", s.requireAdmin(s.handleDeleteAirdrop))
	mux.Handle("GET /v1/airdrops", s.requireUser(s.handleActiveAirdrops))
	mux.Handle("POST /v1/airdrops/{id}/claim", s.requireUser(s.handleClaimAirdrop))
}
func (s *Server) handleAdminAirdrops(w http.ResponseWriter, r *http.Request, _ *Claims) {
	list, err := s.App.Store.ListAirdrops(r.Context())
	if err != nil {
		shopError(w, err)
		return
	}
	ok(w, map[string]any{"airdrops": list})
}
func (s *Server) handleSaveAirdrop(w http.ResponseWriter, r *http.Request, _ *Claims) {
	var c lottery.AirdropConfig
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, 400, "空投配置格式无效")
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
	ok(w, saved)
}
func (s *Server) handleDeleteAirdrop(w http.ResponseWriter, r *http.Request, _ *Claims) {
	id, err := pathID(r)
	if err != nil {
		fail(w, 400, 400, "invalid id")
		return
	}
	if err = s.App.Store.DeleteAirdrop(r.Context(), id); err != nil {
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
	list, err := s.App.Store.ActiveAirdrops(r.Context(), c.UserID)
	if err != nil {
		shopError(w, err)
		return
	}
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
	result, err := s.App.Store.ClaimAirdrop(r.Context(), c.UserID, id)
	if err != nil {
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
