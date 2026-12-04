package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"lotteryd/internal/store"
)

func (s *Server) handleMyInventory(w http.ResponseWriter, r *http.Request, claims *Claims) {
	s.writeInventory(w, r, claims.UserID)
}

func (s *Server) handleActivateInventory(w http.ResponseWriter, r *http.Request, claims *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	var change store.InventoryActivation
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if err := d.Decode(&change); err != nil || d.Decode(new(any)) != io.EOF || !rechargeRequestID.MatchString(change.RequestID) || change.ItemID <= 0 || change.BatchID < 0 {
		fail(w, 400, 400, "invalid inventory activation")
		return
	}
	if s.App.Cfg.DisableSettlement {
		fail(w, 403, 403, "inventory changes disabled in this environment")
		return
	}
	applied, err := s.App.Store.ActivateInventory(r.Context(), claims.UserID, change)
	if errors.Is(err, store.ErrInventoryConflict) || errors.Is(err, store.ErrInsufficientItem) {
		fail(w, 409, 409, "道具状态已变化，请刷新后重试")
		return
	}
	if err != nil {
		shopError(w, err)
		return
	}
	ok(w, map[string]bool{"applied": applied})
}

func (s *Server) handleDiscardInventory(w http.ResponseWriter, r *http.Request, claims *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	var change store.InventoryDiscard
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if err := d.Decode(&change); err != nil || d.Decode(new(any)) != io.EOF || !rechargeRequestID.MatchString(change.RequestID) || change.ItemID <= 0 || change.Quantity < 1 || change.Quantity > 9007199254740991 {
		fail(w, 400, 400, "invalid inventory discard")
		return
	}
	if s.App.Cfg.DisableSettlement {
		fail(w, 403, 403, "inventory changes disabled in this environment")
		return
	}
	applied, err := s.App.Store.DiscardInventory(r.Context(), claims.UserID, change)
	if errors.Is(err, store.ErrInventoryConflict) {
		fail(w, 409, 409, err.Error())
		return
	}
	if errors.Is(err, store.ErrInsufficientItem) {
		fail(w, 409, 409, "失效道具数量已变化，请刷新后重试")
		return
	}
	if err != nil {
		shopError(w, err)
		return
	}
	ok(w, map[string]bool{"applied": applied})
}
func (s *Server) handleAdminInventory(w http.ResponseWriter, r *http.Request, _ *Claims) {
	userID, valid := s.pointsTarget(w, r)
	if !valid {
		return
	}
	s.writeInventory(w, r, userID)
}
func (s *Server) writeInventory(w http.ResponseWriter, r *http.Request, userID int64) {
	w.Header().Set("Cache-Control", "no-store")
	page, size := 1, 20
	for key, target := range map[string]*int{"page": &page, "page_size": &size} {
		if raw := r.URL.Query().Get(key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 1000000 || (key == "page_size" && n > 50) {
				fail(w, 400, 400, "invalid pagination")
				return
			}
			*target = n
		}
	}
	result, err := s.App.Store.Inventory(r.Context(), userID, page, size)
	if err != nil {
		shopError(w, err)
		return
	}
	ok(w, result)
}
func (s *Server) handleChangeInventory(w http.ResponseWriter, r *http.Request, claims *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	var change store.InventoryChange
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if err := d.Decode(&change); err != nil || d.Decode(new(any)) != io.EOF || !rechargeRequestID.MatchString(change.RequestID) || change.ItemID <= 0 || change.Quantity < 1 || change.Quantity > 1000000 || (change.Operation != "grant" && change.Operation != "delete") {
		fail(w, 400, 400, "invalid inventory change")
		return
	}
	if s.App.Cfg.DisableSettlement {
		fail(w, 403, 403, "inventory changes disabled in this environment")
		return
	}
	userID, valid := s.pointsTarget(w, r)
	if !valid {
		return
	}
	applied, err := s.App.Store.ChangeInventory(r.Context(), claims.UserID, userID, change)
	if errors.Is(err, store.ErrInventoryConflict) {
		fail(w, 409, 409, err.Error())
		return
	}
	if errors.Is(err, store.ErrInsufficientItem) {
		fail(w, 409, 409, "道具数量不足或赠送数量超过上限")
		return
	}
	if err != nil {
		shopError(w, err)
		return
	}
	ok(w, map[string]bool{"applied": applied})
}
