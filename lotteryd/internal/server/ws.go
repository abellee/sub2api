package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"lotteryd/internal/app"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
)

// ---- WebSocket 实时推送 ----
//
// 客户端连接 GET /v1/ws?token=<jwt>（浏览器 WS 无法携带 Authorization 头，
// 走 query 参数，鉴权与 HTTP 接口同一套 local/introspect 逻辑）。
// 连接建立即推送一次当前符合条件且未参与的活动，以及符合可参与条件的进行中任务；
// 此后每当活动或任务发生变化（由各 handler 调 hub.Wake()）或每 30s 兜底 tick 时，
// 重新计算资格，发现新的可参与活动/任务才推送（已推过的 ID 不重发，
// 前端另有 localStorage 去重）。

const (
	wsWriteWait       = 10 * time.Second
	wsPongWait        = 60 * time.Second
	wsPingPeriod      = (wsPongWait * 9) / 10
	wsTickEvery       = 30 * time.Second
	wsMaxMessageBytes = 1 << 20
	// Serialized messages bound each client's pending payloads to 8 MiB.
	wsSendQueueSize = (8 << 20) / wsMaxMessageBytes
)

type emberRun struct {
	Version  string    `json:"ember_version,omitempty"`
	Eligible bool      `json:"eligible"`
	ID       int64     `json:"id"`
	StartsAt time.Time `json:"starts_at"`
	DrawsAt  time.Time `json:"draws_at"`
}

type wsOutMessage struct {
	Embers     []emberRun               `json:"embers,omitempty"`
	Airdrops   []store.AirdropRun       `json:"airdrops,omitempty"`
	ServerTime *time.Time               `json:"server_time,omitempty"`
	Type       string                   `json:"type"` // lottery_prompt | task_prompt | lottery_win | item_granted | pong
	Activity   *app.ActivityView        `json:"activity,omitempty"`
	Task       *app.TaskPromptView      `json:"task,omitempty"`
	Winner     *lottery.Winner          `json:"winner,omitempty"`
	ItemEffect *store.ItemEffectReceipt `json:"item_effect,omitempty"`
	ItemGrant  *store.ItemGrant         `json:"item_grant,omitempty"`
}

type wsClient struct {
	mu            sync.Mutex
	closed        bool
	conn          *websocket.Conn
	userID        int64
	bearer        string
	email         string
	role          string
	regAt         *time.Time
	send          chan []byte
	done          chan struct{}
	lastIDs       map[int64]bool // 已推送过的活动 ID
	lastTaskIDs   map[int64]bool // 已推送过的任务 ID
	lastWinIDs    map[int64]bool // 已见过的中奖 ID。连接后先记下存量，只推之后的新中奖。
	winsReady     bool
	lastEffectIDs map[string]bool
	lastGrantIDs  map[int64]bool
	airdropState  string
	emberState    string
}

type wsHub struct {
	sv                 *Server
	mu                 sync.Mutex
	clients            map[*wsClient]struct{}
	wake               chan struct{}
	airdropGlobalState string
}

func newWSHub(sv *Server) *wsHub {
	return &wsHub{sv: sv, clients: map[*wsClient]struct{}{}, wake: make(chan struct{}, 1)}
}

// Wake 唤醒 hub 立即重算一次资格（活动变化时由 handler 调用）。
func (h *wsHub) Wake() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// Run 阻塞运行 hub（cmd/lotteryd 里放独立 goroutine）。
func (h *wsHub) Run(ctx context.Context) {
	stop := context.AfterFunc(ctx, h.closeAll)
	defer stop()
	ticker := time.NewTicker(wsTickEvery)
	defer ticker.Stop()
	airTicker := time.NewTicker(time.Second)
	defer airTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-airTicker.C:
			if h.sv.App.Store.SyncAirdrops(ctx, time.Now()) == nil {
				h.broadcastAirdrops(ctx)
			}
			continue
		case <-h.sv.App.Store.ItemEffectChanges():
			h.broadcastItemEffects(ctx)
			continue
		case <-h.sv.App.Store.ItemGrantChanges():
			h.broadcastItemGrants(ctx)
			continue
		case <-h.wake:
		case <-ticker.C:
		}
		h.broadcastEligibility(ctx)
	}
}

func (h *wsHub) closeAll() {
	h.mu.Lock()
	clients := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.Unlock()
	for _, c := range clients {
		h.remove(c)
	}
}

func (h *wsHub) add(c *wsClient) {
	h.mu.Lock()
	c.done = make(chan struct{})
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *wsHub) remove(c *wsClient) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		c.closed = true
		close(c.done)
	}
	h.mu.Unlock()
	if c.conn != nil {
		_ = c.conn.Close()
	}
}

func (h *wsHub) broadcastEligibility(ctx context.Context) {
	h.mu.Lock()
	groups := map[wsIdentity][]*wsClient{}
	for c := range h.clients {
		key := wsIdentity{c.userID, c.email, c.role, c.bearer}
		groups[key] = append(groups[key], c)
	}
	h.mu.Unlock()
	for _, clients := range groups {
		h.pushGroup(ctx, clients)
	}
}

type wsIdentity struct {
	userID              int64
	email, role, bearer string
}

// The same signed-in user may have several tabs. Calculate once, deliver to each.
func (h *wsHub) pushIfNew(ctx context.Context, c *wsClient) { h.pushGroup(ctx, []*wsClient{c}) }

func commonSeen(clients []*wsClient, tasks bool) map[int64]bool {
	out := map[int64]bool{}
	for i, c := range clients {
		ids := c.lastIDs
		if tasks {
			ids = c.lastTaskIDs
		}
		if i == 0 {
			for id, seen := range ids {
				if seen {
					out[id] = true
				}
			}
			continue
		}
		for id := range out {
			if !ids[id] {
				delete(out, id)
			}
		}
	}
	return out
}

func (h *wsHub) pushGroup(ctx context.Context, clients []*wsClient) {
	if len(clients) == 0 {
		return
	}
	for _, c := range clients {
		c.mu.Lock()
		defer c.mu.Unlock()
	}
	first := clients[0]
	usageCtx := app.WithUserUsageBearer(ctx, first.userID, first.bearer)
	activities, activityErr := h.sv.App.PromptList(usageCtx, first.userID, first.email, first.regAt, commonSeen(clients, false), true)
	tasks, _ := h.sv.App.TaskPromptListExcluding(ctx, first.userID, first.email, first.role, first.regAt, commonSeen(clients, true))
	wins, winErr := h.sv.App.MyWinnings(first.userID)
	grants, grantErr := h.sv.App.Store.RecentItemGrants(ctx, first.userID)
	effects, effectErr := h.sv.App.Store.RecentItemEffects(ctx, first.userID)
	airdrops, airErr := h.sv.App.ActiveAirdrops(usageCtx, first.userID, first.email, first.regAt, true)
	for _, c := range clients {
		if (activityErr == nil && !h.sendLottery(c, activities)) || !h.sendTasks(c, tasks) {
			continue
		}
		if winErr == nil {
			h.sendWins(c, wins)
		}
		if grantErr == nil {
			h.sendItemGrants(c, grants)
		}
		if effectErr == nil {
			h.sendItemEffects(c, effects)
		}
		if airErr == nil {
			h.sendAirdrops(c, airdrops)
		}
	}
}

// pendingWinMessages 第一次只登记已有中奖，不发送。之后按从早到晚返回新中奖。
func pendingWinMessages(known map[int64]bool, ready bool, wins []lottery.Winner) ([]wsOutMessage, bool) {
	if !ready {
		for _, w := range wins {
			if w.PrizeType == lottery.PrizeItem && w.Fulfillment != lottery.FulfillmentDone {
				continue
			}
			known[w.ID] = true
		}
		return nil, true
	}
	msgs := make([]wsOutMessage, 0)
	for i := len(wins) - 1; i >= 0; i-- {
		if wins[i].PrizeType == lottery.PrizeItem && wins[i].Fulfillment != lottery.FulfillmentDone {
			continue
		}
		if known[wins[i].ID] {
			continue
		}
		cp := wins[i]
		known[cp.ID] = true
		msgs = append(msgs, wsOutMessage{Type: "lottery_win", Winner: &cp})
	}
	return msgs, true
}

func (h *wsHub) pushWins(c *wsClient) bool {
	wins, err := h.sv.App.MyWinnings(c.userID)
	if err != nil {
		return true
	}
	return h.sendWins(c, wins)
}

func (h *wsHub) sendWins(c *wsClient, wins []lottery.Winner) bool {
	if c.lastWinIDs == nil {
		c.lastWinIDs = map[int64]bool{}
	}
	msgs, ready := pendingWinMessages(c.lastWinIDs, c.winsReady, wins)
	c.winsReady = ready
	for _, msg := range msgs {
		if !h.trySend(c, msg) {
			return false
		}
	}
	return true
}

func (h *wsHub) trySend(c *wsClient, msg wsOutMessage) bool {
	h.mu.Lock()
	closed := c.closed
	h.mu.Unlock()
	if closed {
		return false
	}
	payload, err := json.Marshal(msg)
	if err != nil || len(payload) > wsMaxMessageBytes {
		slog.Warn("websocket message rejected", "user_id", c.userID, "type", msg.Type, "bytes", len(payload), "error", err)
		h.remove(c)
		return false
	}
	select {
	case <-c.done:
		return false
	case c.send <- payload:
		return true
	default:
	}
	// Bursts wait for the writer without holding the hub lock or growing the queue.
	timer := time.NewTimer(wsWriteWait)
	defer timer.Stop()
	select {
	case <-c.done:
		return false
	case c.send <- payload:
		return true
	case <-timer.C:
		slog.Warn("websocket slow client disconnected", "user_id", c.userID)
		h.remove(c)
		return false
	}
}

func (h *wsHub) pushLottery(ctx context.Context, c *wsClient) bool {
	views, err := h.sv.App.PromptList(app.WithUserUsageBearer(ctx, c.userID, c.bearer), c.userID, c.email, c.regAt, c.lastIDs, true)
	if err != nil {
		return true
	}
	return h.sendLottery(c, views)
}

func (h *wsHub) sendLottery(c *wsClient, views []app.ActivityView) bool {
	if c.lastIDs == nil {
		c.lastIDs = map[int64]bool{}
	}
	var runs []emberRun
activities:
	for i := range views {
		v := &views[i]
		for _, p := range v.Prizes {
			if p.PrizeType == lottery.PrizeEmberBalance {
				runs = append(runs, emberRun{ID: v.ID, StartsAt: v.StartsAt, DrawsAt: v.DrawsAt, Eligible: v.Eligible})
				continue activities
			}
		}
		if v.Phase != "joining" && v.Phase != "upcoming" {
			continue
		}
		if c.lastIDs[v.ID] {
			continue
		}
		c.lastIDs[v.ID] = true
		if !h.trySend(c, wsOutMessage{Type: "lottery_prompt", Activity: v}) {
			return false
		}
	}
	// 余烬发完整时间表，便于取消或改期时撤回旧提醒。普通抽奖仍按 ID 只推一次。
	if len(runs) == 0 && c.emberState == "" {
		return true
	}
	raw, _ := json.Marshal(runs)
	if c.emberState != string(raw) {
		now := time.Now().UTC()
		if !h.trySend(c, wsOutMessage{Type: "ember_state", Embers: runs, ServerTime: &now}) {
			return false
		}
		c.emberState = string(raw)
	}
	return true
}

func (h *wsHub) pushTasks(ctx context.Context, c *wsClient) bool {
	tasks, err := h.sv.App.TaskPromptListExcluding(ctx, c.userID, c.email, c.role, c.regAt, c.lastTaskIDs)
	if err != nil {
		return true
	}
	return h.sendTasks(c, tasks)
}

func (h *wsHub) sendTasks(c *wsClient, tasks []app.TaskPromptView) bool {
	if c.lastTaskIDs == nil {
		c.lastTaskIDs = map[int64]bool{}
	}
	for i := range tasks {
		t := &tasks[i]
		if c.lastTaskIDs[t.ID] {
			continue
		}
		c.lastTaskIDs[t.ID] = true
		if !h.trySend(c, wsOutMessage{Type: "task_prompt", Task: t}) {
			return false
		}
	}
	return true
}

// ServeWS 处理 WS 升级与连接生命周期。挂在 GET /v1/ws。
func (s *Server) ServeWS(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		http.Error(w, "missing token", http.StatusUnauthorized)
		return
	}
	claims, err := s.claimsFromToken(r.Context(), token)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	upgrader := websocket.Upgrader{
		// 鉴权已在上方完成；跨站由 token 把关，放行任意 Origin。
		CheckOrigin: func(*http.Request) bool { return true },
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &wsClient{
		conn:        conn,
		userID:      claims.UserID,
		bearer:      token,
		email:       claims.Email,
		role:        claims.Role,
		regAt:       claims.RegisteredAt,
		send:        make(chan []byte, wsSendQueueSize),
		lastIDs:     map[int64]bool{},
		lastTaskIDs: map[int64]bool{},
	}
	s.wsHub.add(c)
	go s.wsWritePump(c)
	go s.wsHub.pushIfNew(r.Context(), c) // 连接建立立即推送一次
	s.wsReadPump(c)                      // 阻塞读（仅用于保活与退出），直到连接断开
}

func (s *Server) wsWritePump(c *wsClient) {
	ticker := time.NewTicker(wsPingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case <-c.done:
			return
		case msg := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				s.wsHub.remove(c)
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				s.wsHub.remove(c)
				return
			}
		}
	}
}

// wsReadPump 只做保活：收到 pong 刷新读超时，连接断开时清理。
func (s *Server) wsReadPump(c *wsClient) {
	defer func() {
		s.wsHub.remove(c)
		_ = c.conn.Close()
	}()
	_ = c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
		return nil
	})
	for {
		mt, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		_ = c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
		// 应用层心跳：客户端发 {"type":"ping"}，回 {"type":"pong"}
		if mt == websocket.TextMessage && len(data) > 0 && data[0] == '{' {
			var m struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(data, &m) != nil {
				continue
			}
			if m.Type == "ping" {
				now := time.Now().UTC()
				s.wsHub.trySend(c, wsOutMessage{Type: "pong", ServerTime: &now})
			} else if m.Type == "airdrop_sync" {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				list, err := s.App.ActiveAirdrops(app.WithUserUsageBearer(ctx, c.userID, c.bearer), c.userID, c.email, c.regAt, true)
				c.mu.Lock()
				s.wsHub.pushLottery(ctx, c)
				cancel()
				if err == nil {
					c.airdropState = ""
					s.wsHub.sendAirdrops(c, list)
				}
				c.mu.Unlock()
			}
		}
	}
}

func (h *wsHub) sendAirdrops(c *wsClient, list []store.AirdropRun) {
	raw, err := json.Marshal(list)
	if err != nil || string(raw) == c.airdropState {
		return
	}
	now := time.Now().UTC()
	msg := wsOutMessage{Type: "airdrop_state", ServerTime: &now}
	for _, r := range list {
		if r.Config.IsEmber() {
			msg.Embers = append(msg.Embers, emberRun{ID: r.ID, StartsAt: r.StartsAt, DrawsAt: r.EndsAt, Eligible: r.EmberEligible, Version: r.EmberVersion})
		} else {
			msg.Airdrops = append(msg.Airdrops, r)
		}
	}
	if h.trySend(c, msg) {
		c.airdropState = string(raw)
	}
}
func (h *wsHub) broadcastAirdrops(ctx context.Context) {
	list, err := h.sv.App.Store.ActiveAirdrops(ctx, 0, true)
	if err != nil {
		return
	}
	raw, err := json.Marshal(list)
	if err != nil || len(list) == 0 && string(raw) == h.airdropGlobalState {
		return
	}
	h.airdropGlobalState = string(raw)
	h.mu.Lock()
	groups := map[int64][]*wsClient{}
	for c := range h.clients {
		groups[c.userID] = append(groups[c.userID], c)
	}
	h.mu.Unlock()
	for uid, clients := range groups {
		first := clients[0]
		list, err := h.sv.App.ActiveAirdrops(app.WithUserUsageBearer(ctx, uid, first.bearer), uid, first.email, first.regAt, true)
		if err != nil {
			continue
		}
		for _, c := range clients {
			c.mu.Lock()
			h.sendAirdrops(c, list)
			c.mu.Unlock()
		}
	}
}
