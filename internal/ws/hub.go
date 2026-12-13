package ws

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"duaan-backend/internal/config"
	"duaan-backend/internal/store"

	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = 25 * time.Second
	maxMessageSize = 64 * 1024 // 64KB
)

var validRoomCode = regexp.MustCompile(`^[A-Z]{5}$`)

type Client struct {
	hub      *Hub
	conn     *websocket.Conn
	send     chan []byte
	roomCode string
	role     string // "host" | "partner"
	roleMu   sync.RWMutex
	closed   bool
	mu       sync.Mutex
}

func (c *Client) getRole() string {
	c.roleMu.RLock()
	defer c.roleMu.RUnlock()
	return c.role
}

func (c *Client) setRole(role string) {
	c.roleMu.Lock()
	c.role = role
	c.roleMu.Unlock()
}

type LocalRoom struct {
	code      string
	clients   map[*Client]bool
	cancelSub func()

	persistMu    sync.Mutex
	pendingState json.RawMessage
	persistTimer *time.Timer
	persisting   bool
}

type Hub struct {
	cfg        config.Config
	stateStore store.RoomStateStore
	pgStore    *store.PostgresStore
	instanceID string
	upgrader   websocket.Upgrader

	mu    sync.RWMutex
	rooms map[string]*LocalRoom
}

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func NewHub(cfg config.Config, stateStore store.RoomStateStore, pgStore *store.PostgresStore) *Hub {
	h := &Hub{
		cfg:        cfg,
		stateStore: stateStore,
		pgStore:    pgStore,
		instanceID: randomID(),
		rooms:      make(map[string]*LocalRoom),
	}
	h.upgrader = websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin: func(r *http.Request) bool {
			return cfg.IsOriginAllowed(r.Header.Get("Origin"))
		},
	}
	return h
}

func (h *Hub) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	tp, ok := h.stateStore.ConsumeWSTicket(r.Context(), ticket)
	if !ok || tp == nil {
		http.Error(w, "invalid or expired ws ticket", http.StatusUnauthorized)
		return
	}

	code := strings.ToUpper(strings.TrimSpace(tp.RoomCode))
	role := strings.ToLower(strings.TrimSpace(tp.Role))
	if !validRoomCode.MatchString(code) {
		http.Error(w, "invalid room code (must be 5 uppercase letters)", http.StatusBadRequest)
		return
	}
	if role != "host" && role != "partner" {
		http.Error(w, "invalid role (must be host or partner)", http.StatusBadRequest)
		return
	}

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[ws] upgrade error: %v", err)
		return
	}

	client := &Client{
		hub:      h,
		conn:     conn,
		send:     make(chan []byte, 64),
		roomCode: code,
		role:     role,
	}

	// Jika partner gabung, pastikan room memang ada di lokal, Redis, atau fallback PostgreSQL
	if role == "partner" {
		existsLocal := h.hasLocalHost(code)
		existsRedis, _ := h.stateStore.Exists(r.Context(), code)
		if !existsLocal && !existsRedis {
			restored := false
			if h.pgStore != nil {
				if rec, pgErr := h.pgStore.GetRoomByCode(r.Context(), code); pgErr == nil && rec != nil {
					if len(rec.StateJSON) > 0 {
						_ = h.stateStore.SaveState(r.Context(), code, rec.StateJSON)
					}
					restored = true
				}
			}
			if !restored {
				errMsg, _ := json.Marshal(map[string]any{
					"type":    "ROOM_ERROR",
					"code":    "NOT_FOUND",
					"message": "Room " + code + " tidak ditemukan atau sudah berakhir.",
				})
				_ = conn.WriteMessage(websocket.TextMessage, errMsg)
				_ = conn.Close()
				return
			}
		}
	}

	h.register(client)

	// Jika ada snapshot di Redis (misal setelah auto-reconnect / redeploy), langsung kirim ulang
	if snap, err := h.stateStore.GetState(r.Context(), code); err == nil && len(snap) > 0 {
		syncMsg, _ := json.Marshal(map[string]any{
			"type":  "STATE_SYNC",
			"state": json.RawMessage(snap),
		})
		client.enqueue(syncMsg)
	}

	// Kabari peer lain bahwa pemain ini kembali online
	onlineMsg, _ := json.Marshal(map[string]any{
		"type":   "PRESENCE",
		"role":   role,
		"status": "online",
	})
	h.broadcastToRoom(r.Context(), code, role, onlineMsg, client)

	go client.writePump()
	go client.readPump()
}

func (h *Hub) hasLocalHost(code string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	room, ok := h.rooms[code]
	if !ok {
		return false
	}
	for c := range room.clients {
		if c.getRole() == "host" {
			return true
		}
	}
	return false
}

func (h *Hub) RoomExists(ctx context.Context, code string) bool {
	if h.hasLocalHost(code) {
		return true
	}
	ok, err := h.stateStore.Exists(ctx, code)
	if err == nil && ok {
		return true
	}
	if h.pgStore != nil {
		rec, pgErr := h.pgStore.GetRoomByCode(ctx, code)
		if pgErr == nil && rec != nil {
			return true
		}
	}
	return false
}

// BroadcastStateSync mengirim STATE_SYNC otoritatif dari server (misal setelah REST join) ke seluruh klien room.
func (h *Hub) BroadcastStateSync(ctx context.Context, code string, rawState json.RawMessage) {
	if len(rawState) == 0 {
		return
	}
	msg, err := json.Marshal(map[string]any{
		"type":  "STATE_SYNC",
		"state": rawState,
	})
	if err != nil {
		return
	}
	h.broadcastToRoom(ctx, code, "server", msg, nil)
}

// BroadcastHostPromoted mempromosikan koneksi partner aktif menjadi host dan mengirim event HOST_PROMOTED ke room.
func (h *Hub) BroadcastHostPromoted(ctx context.Context, code string, previousHostName string, rawState json.RawMessage) {
	h.promoteLocalPartner(code)
	msg, err := json.Marshal(map[string]any{
		"type":             "HOST_PROMOTED",
		"previousHostName": previousHostName,
		"state":            rawState,
	})
	if err != nil {
		return
	}
	h.broadcastToRoom(ctx, code, "server", msg, nil)
}

func (h *Hub) promoteLocalPartner(code string) {
	h.mu.RLock()
	room, ok := h.rooms[code]
	if !ok {
		h.mu.RUnlock()
		return
	}
	var partners []*Client
	for c := range room.clients {
		if c.getRole() == "partner" {
			partners = append(partners, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range partners {
		c.setRole("host")
	}
}

func (h *Hub) register(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	room, ok := h.rooms[c.roomCode]
	if !ok {
		room = &LocalRoom{
			code:    c.roomCode,
			clients: make(map[*Client]bool),
		}
		room.cancelSub = h.stateStore.Subscribe(context.Background(), c.roomCode, func(env store.PubSubEnvelope) {
			if env.InstanceID == h.instanceID {
				return
			}
			var probe struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(env.Payload, &probe) == nil && probe.Type == "HOST_PROMOTED" {
				h.promoteLocalPartner(c.roomCode)
			}
			h.deliverLocal(c.roomCode, env.SenderRole, env.Payload, nil)
		})
		h.rooms[c.roomCode] = room
	}

	// Batasi 1 koneksi aktif per peran (host/partner) — jika reconnect, tutup socket lama dengan rapi
	cRole := c.getRole()
	for existing := range room.clients {
		if existing.getRole() == cRole && existing != c {
			delete(room.clients, existing)
			existing.close()
		}
	}

	room.clients[c] = true
}

func (h *Hub) unregister(c *Client) {
	var roomToFlush *LocalRoom
	h.mu.Lock()
	room, ok := h.rooms[c.roomCode]
	if ok {
		if _, exists := room.clients[c]; exists {
			delete(room.clients, c)
			c.close()
		}
		if len(room.clients) == 0 {
			if room.cancelSub != nil {
				room.cancelSub()
			}
			delete(h.rooms, c.roomCode)
			roomToFlush = room
		}
	}
	h.mu.Unlock()

	if roomToFlush != nil {
		h.flushRoomPersist(roomToFlush)
	}

	// Kirim status 'away' untuk memicu banner Grace Period 5 menit di perangkat pasangan
	role := c.getRole()
	awayMsg, _ := json.Marshal(map[string]any{
		"type":   "PRESENCE",
		"role":   role,
		"status": "away",
	})
	h.broadcastToRoom(context.Background(), c.roomCode, role, awayMsg, c)
}

func (h *Hub) deliverLocal(code string, senderRole string, payload []byte, exclude *Client) {
	h.mu.RLock()
	room, ok := h.rooms[code]
	if !ok {
		h.mu.RUnlock()
		return
	}
	targets := make([]*Client, 0, len(room.clients))
	for c := range room.clients {
		if c == exclude {
			continue
		}
		// Jangan pantulkan pesan ke peran yang sama dari instance lain
		if exclude == nil && c.getRole() == senderRole {
			continue
		}
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	for _, c := range targets {
		c.enqueue(payload)
	}
}

func (h *Hub) broadcastToRoom(ctx context.Context, code string, senderRole string, payload []byte, exclude *Client) {
	h.deliverLocal(code, senderRole, payload, exclude)
	_ = h.stateStore.Publish(ctx, code, store.PubSubEnvelope{
		InstanceID: h.instanceID,
		SenderRole: senderRole,
		Payload:    json.RawMessage(payload),
	})
}

func (h *Hub) handleIncomingMessage(c *Client, raw []byte) {
	var envelope struct {
		Type  string          `json:"type"`
		State json.RawMessage `json:"state"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	role := c.getRole()

	// Host adalah sumber otoritatif untuk STATE_SYNC -> simpan ke Redis & metadata ke Supabase Postgres (debounced & serialized)
	if envelope.Type == "STATE_SYNC" && role == "host" && len(envelope.State) > 0 {
		if h.shouldPreserveServerPartner(ctx, c.roomCode, envelope.State) {
			if snap, err := h.stateStore.GetState(ctx, c.roomCode); err == nil && len(snap) > 0 {
				syncMsg, _ := json.Marshal(map[string]any{
					"type":  "STATE_SYNC",
					"state": json.RawMessage(snap),
				})
				c.enqueue(syncMsg)
			}
			return
		}
		if err := h.stateStore.SaveState(ctx, c.roomCode, envelope.State); err != nil {
			log.Printf("[store] save state %s failed: %v", c.roomCode, err)
		}
		h.schedulePersist(c.roomCode, envelope.State)
	}

	// Teruskan pesan ke pasangan (lokal + Redis Pub/Sub)
	h.broadcastToRoom(ctx, c.roomCode, role, raw, c)
}

func (h *Hub) schedulePersist(roomCode string, rawState json.RawMessage) {
	if h.pgStore == nil || len(rawState) == 0 {
		return
	}
	h.mu.RLock()
	room, ok := h.rooms[roomCode]
	h.mu.RUnlock()
	if !ok {
		go h.persistToPostgres(roomCode, rawState)
		return
	}

	copied := make(json.RawMessage, len(rawState))
	copy(copied, rawState)

	var statusProbe struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(copied, &statusProbe)
	immediate := statusProbe.Status == "lobby" || statusProbe.Status == "recap" || statusProbe.Status == "home"

	room.persistMu.Lock()
	room.pendingState = copied
	if room.persistTimer != nil {
		room.persistTimer.Stop()
		room.persistTimer = nil
	}
	if immediate {
		room.persistMu.Unlock()
		go h.drainRoomPersist(room)
		return
	}
	room.persistTimer = time.AfterFunc(400*time.Millisecond, func() {
		h.drainRoomPersist(room)
	})
	room.persistMu.Unlock()
}

func (h *Hub) flushRoomPersist(room *LocalRoom) {
	if h.pgStore == nil || room == nil {
		return
	}
	room.persistMu.Lock()
	if room.persistTimer != nil {
		room.persistTimer.Stop()
		room.persistTimer = nil
	}
	hasPending := len(room.pendingState) > 0
	room.persistMu.Unlock()
	if hasPending {
		h.drainRoomPersist(room)
	}
}

func (h *Hub) drainRoomPersist(room *LocalRoom) {
	if h.pgStore == nil || room == nil {
		return
	}
	room.persistMu.Lock()
	if room.persisting {
		room.persistMu.Unlock()
		return
	}
	room.persisting = true
	room.persistMu.Unlock()

	for {
		room.persistMu.Lock()
		next := room.pendingState
		room.pendingState = nil
		if len(next) == 0 {
			room.persisting = false
			room.persistMu.Unlock()
			return
		}
		room.persistMu.Unlock()

		h.persistToPostgres(room.code, next)
	}
}

func (h *Hub) persistToPostgres(roomCode string, rawState json.RawMessage) {
	if h.pgStore == nil {
		return
	}
	var parsed struct {
		GameID  string `json:"gameId"`
		Mood    string `json:"mood"`
		Status  string `json:"status"`
		Players struct {
			Host    *struct{ Name string `json:"name"` } `json:"host"`
			Partner *struct{ Name string `json:"name"` } `json:"partner"`
		} `json:"players"`
	}
	if err := json.Unmarshal(rawState, &parsed); err != nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	hostName := "Host"
	if parsed.Players.Host != nil && parsed.Players.Host.Name != "" {
		hostName = parsed.Players.Host.Name
	}
	partnerName := ""
	if parsed.Players.Partner != nil {
		partnerName = parsed.Players.Partner.Name
	}

	if err := h.pgStore.UpdateRoomState(ctx, roomCode, parsed.GameID, parsed.Mood, hostName, partnerName, parsed.Status, rawState); err != nil {
		log.Printf("[postgres] update room %s failed: %v", roomCode, err)
	}
}

func (h *Hub) shouldPreserveServerPartner(ctx context.Context, roomCode string, incomingRaw json.RawMessage) bool {
	type probe struct {
		Mode    string `json:"mode"`
		Status  string `json:"status"`
		Players struct {
			Partner json.RawMessage `json:"partner"`
		} `json:"players"`
	}
	var inc probe
	if err := json.Unmarshal(incomingRaw, &inc); err != nil {
		return false
	}
	if inc.Mode != "sync" || (inc.Status != "lobby" && inc.Status != "home") {
		return false
	}
	incPartner := strings.TrimSpace(string(inc.Players.Partner))
	if incPartner != "" && incPartner != "null" {
		return false
	}
	snap, err := h.stateStore.GetState(ctx, roomCode)
	if err != nil || len(snap) == 0 {
		return false
	}
	var cur probe
	if err := json.Unmarshal(snap, &cur); err != nil {
		return false
	}
	curPartner := strings.TrimSpace(string(cur.Players.Partner))
	return curPartner != "" && curPartner != "null"
}

func (c *Client) enqueue(msg []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	select {
	case c.send <- msg:
	default:
		// Drop jika buffer penuh agar tidak memblokir hub
	}
}

func (c *Client) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.send)
		_ = c.conn.Close()
	}
}

func (c *Client) readPump() {
	defer func() {
		c.hub.unregister(c)
	}()

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, message, err := c.conn.ReadMessage()
		if err != nil {
			break
		}
		c.hub.handleIncomingMessage(c, message)
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.close()
	}()

	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
