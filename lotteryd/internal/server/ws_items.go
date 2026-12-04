package server

import (
	"context"
	"lotteryd/internal/store"
)

func (h *wsHub) broadcastItemGrants(ctx context.Context) {
	h.mu.Lock()
	groups := map[int64][]*wsClient{}
	for c := range h.clients {
		groups[c.userID] = append(groups[c.userID], c)
	}
	h.mu.Unlock()
	for uid, clients := range groups {
		grants, err := h.sv.App.Store.RecentItemGrants(ctx, uid)
		if err != nil {
			continue
		}
		for _, c := range clients {
			c.mu.Lock()
			h.sendItemGrants(c, grants)
			c.mu.Unlock()
		}
	}
}

func (h *wsHub) sendItemGrants(c *wsClient, grants []store.ItemGrant) {
	if c.lastGrantIDs == nil {
		c.lastGrantIDs = map[int64]bool{}
	}
	seen := map[int64]bool{}
	for i := range grants {
		g := &grants[i]
		if g.UserID != c.userID {
			continue
		}
		if !c.lastGrantIDs[g.ID] && !h.trySend(c, wsOutMessage{Type: "item_granted", ItemGrant: g}) {
			return
		}
		seen[g.ID] = true
	}
	c.lastGrantIDs = seen
}
