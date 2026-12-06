package server

import (
	"context"
	"lotteryd/internal/store"
	"net/http"
)

func (s *Server) handleMyItemEffects(w http.ResponseWriter, r *http.Request, claims *Claims) {
	w.Header().Set("Cache-Control", "no-store")
	items, err := s.App.Store.RecentItemEffects(r.Context(), claims.UserID)
	if err != nil {
		internalError(w, err)
		return
	}
	ok(w, map[string]any{"items": items})
}

func (h *wsHub) broadcastItemEffects(ctx context.Context) {
	h.mu.Lock()
	groups := map[int64][]*wsClient{}
	for c := range h.clients {
		groups[c.userID] = append(groups[c.userID], c)
	}
	h.mu.Unlock()
	for uid, clients := range groups {
		receipts, err := h.sv.App.Store.RecentItemEffects(ctx, uid)
		if err != nil {
			continue
		}
		for _, c := range clients {
			c.mu.Lock()
			h.sendItemEffects(c, receipts)
			c.mu.Unlock()
		}
	}
}

func (h *wsHub) sendItemEffects(c *wsClient, receipts []store.ItemEffectReceipt) {
	if c.lastEffectIDs == nil {
		c.lastEffectIDs = map[string]bool{}
	}
	seen := map[string]bool{}
	for i := range receipts {
		r := &receipts[i]
		if r.UserID != c.userID {
			continue
		}
		if !c.lastEffectIDs[r.ID] && !h.trySend(c, wsOutMessage{Type: "item_effect_completed", ItemEffect: r}) {
			return
		}
		seen[r.ID] = true
	}
	c.lastEffectIDs = seen
}
