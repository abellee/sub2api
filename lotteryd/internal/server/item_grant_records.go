package server

import (
	"lotteryd/internal/sub2api"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) handleItemGrantRecords(w http.ResponseWriter, r *http.Request, _ *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 1000000 {
			fail(w, 400, 400, "invalid pagination")
			return
		}
		page = n
	}
	var configID int64
	if r.PathValue("id") != "" {
		var err error
		configID, err = pathID(r)
		if err != nil {
			fail(w, 400, 400, "invalid id")
			return
		}
	}
	records, err := s.App.Store.ListItemGrantRecords(r.Context(), page, configID)
	if err != nil {
		shopError(w, err)
		return
	}
	users := map[int64]*sub2api.RegisteredUser{}
	for i := range records.Items {
		record := &records.Items[i]
		user, loaded := users[record.UserID]
		if !loaded {
			user, err = s.App.Sub2API.GetUser(r.Context(), record.UserID, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			if err != nil {
				fail(w, 502, 502, "无法加载发放用户信息，请重试")
				return
			}
			users[record.UserID] = user
		}
		record.Email, record.Notes = user.Email, user.Notes
	}
	ok(w, records)
}
