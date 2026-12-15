package server

import (
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) handleAirdropParticipants(w http.ResponseWriter, r *http.Request, _ *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	configID, err := pathID(r)
	if err != nil || configID <= 0 {
		fail(w, 400, 400, "invalid id")
		return
	}
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 1000000 {
			fail(w, 400, 400, "invalid pagination")
			return
		}
	}
	participants, err := s.App.Store.ListAirdropParticipants(r.Context(), configID, page)
	if err != nil {
		shopError(w, err)
		return
	}
	for i := range participants.Items {
		participant := &participants.Items[i]
		user, err := s.App.Sub2API.GetUser(r.Context(), participant.UserID, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil {
			fail(w, 502, 502, "无法加载参与用户信息，请重试")
			return
		}
		participant.Email, participant.Notes = user.Email, user.Notes
	}
	ok(w, participants)
}

func (s *Server) handleEmberParticipants(w http.ResponseWriter, r *http.Request, _ *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	id, err := pathID(r)
	if err != nil || id <= 0 {
		fail(w, 400, 400, "invalid id")
		return
	}
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 1000000 {
			fail(w, 400, 400, "invalid pagination")
			return
		}
	}
	result, err := s.App.Store.ListEmberParticipants(r.Context(), id, page)
	if err != nil {
		shopError(w, err)
		return
	}
	for i := range result.Items {
		user, err := s.App.Sub2API.GetUser(r.Context(), result.Items[i].UserID, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil {
			fail(w, 502, 502, "无法加载参与用户信息，请重试")
			return
		}
		result.Items[i].Email = user.Email
	}
	ok(w, result)
}
