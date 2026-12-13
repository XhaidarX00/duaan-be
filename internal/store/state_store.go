package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// PubSubEnvelope dibungkus dengan InstanceID agar instance pengirim tidak memproses echo sendiri.
type PubSubEnvelope struct {
	InstanceID string          `json:"instanceId"`
	SenderRole string          `json:"senderRole"`
	Payload    json.RawMessage `json:"payload"`
}

const wsTicketTTL = 60 * time.Second

// WSTicketPayload menyimpan identitas terverifikasi untuk koneksi WebSocket room.
type WSTicketPayload struct {
	UserID   string `json:"userId"`
	RoomCode string `json:"roomCode"`
	Role     string `json:"role"`
}

type roomMembers struct {
	hostUserID    string
	partnerUserID string
}

// RoomStateStore menyimpan snapshot room (TTL 5 menit) dan menyediakan Pub/Sub lintas instance.
type RoomStateStore interface {
	SaveState(ctx context.Context, roomCode string, state json.RawMessage) error
	GetState(ctx context.Context, roomCode string) (json.RawMessage, error)
	Exists(ctx context.Context, roomCode string) (bool, error)
	DeleteState(ctx context.Context, roomCode string) error
	SetRoomMembers(ctx context.Context, roomCode, hostUserID, partnerUserID string) error
	GetRoomMembers(ctx context.Context, roomCode string) (hostUserID string, partnerUserID string, ok bool)
	Publish(ctx context.Context, roomCode string, env PubSubEnvelope) error
	Subscribe(ctx context.Context, roomCode string, onMessage func(PubSubEnvelope)) (cancel func())
	IssueWSTicket(ctx context.Context, payload WSTicketPayload) (string, error)
	ConsumeWSTicket(ctx context.Context, token string) (*WSTicketPayload, bool)
	Health(ctx context.Context) (string, error)
	Close() error
}

func randomTicketToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// ==========================================================
// 1. IN-MEMORY FALLBACK STORE (DEV LOKAL / SINGLE INSTANCE)
// ==========================================================

type memEntry struct {
	data      json.RawMessage
	expiresAt time.Time
}

type memWSTicket struct {
	payload   WSTicketPayload
	expiresAt time.Time
}

type memMembersEntry struct {
	hostUserID    string
	partnerUserID string
	expiresAt     time.Time
}

type MemoryStore struct {
	mu      sync.RWMutex
	rooms   map[string]memEntry
	members map[string]memMembersEntry
	tickets map[string]memWSTicket
	ttl     time.Duration
}

func NewMemoryStore(ttl time.Duration) *MemoryStore {
	s := &MemoryStore{
		rooms:   make(map[string]memEntry),
		members: make(map[string]memMembersEntry),
		tickets: make(map[string]memWSTicket),
		ttl:     ttl,
	}
	go s.cleanupLoop()
	return s
}

func (m *MemoryStore) cleanupLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		m.mu.Lock()
		for code, entry := range m.rooms {
			if now.After(entry.expiresAt) {
				delete(m.rooms, code)
				delete(m.members, code)
			}
		}
		for code, entry := range m.members {
			if now.After(entry.expiresAt) {
				delete(m.members, code)
			}
		}
		for tok, t := range m.tickets {
			if now.After(t.expiresAt) {
				delete(m.tickets, tok)
			}
		}
		m.mu.Unlock()
	}
}

func (m *MemoryStore) SaveState(_ context.Context, roomCode string, state json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := make(json.RawMessage, len(state))
	copy(copied, state)
	m.rooms[roomCode] = memEntry{data: copied, expiresAt: time.Now().Add(m.ttl)}
	return nil
}

func (m *MemoryStore) GetState(_ context.Context, roomCode string) (json.RawMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry, ok := m.rooms[roomCode]
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, nil
	}
	return entry.data, nil
}

func (m *MemoryStore) Exists(_ context.Context, roomCode string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry, ok := m.rooms[roomCode]
	if !ok || time.Now().After(entry.expiresAt) {
		return false, nil
	}
	return true, nil
}

func (m *MemoryStore) DeleteState(_ context.Context, roomCode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rooms, roomCode)
	delete(m.members, roomCode)
	return nil
}

func (m *MemoryStore) SetRoomMembers(_ context.Context, roomCode, hostUserID, partnerUserID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.members[roomCode] = memMembersEntry{
		hostUserID:    hostUserID,
		partnerUserID: partnerUserID,
		expiresAt:     time.Now().Add(m.ttl),
	}
	return nil
}

func (m *MemoryStore) GetRoomMembers(_ context.Context, roomCode string) (string, string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry, ok := m.members[roomCode]
	if !ok || time.Now().After(entry.expiresAt) {
		return "", "", false
	}
	return entry.hostUserID, entry.partnerUserID, true
}

func (m *MemoryStore) Publish(_ context.Context, _ string, _ PubSubEnvelope) error {
	return nil
}

func (m *MemoryStore) Subscribe(_ context.Context, _ string, _ func(PubSubEnvelope)) func() {
	return func() {}
}

func (m *MemoryStore) IssueWSTicket(_ context.Context, payload WSTicketPayload) (string, error) {
	token, err := randomTicketToken()
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for k, v := range m.tickets {
		if now.After(v.expiresAt) {
			delete(m.tickets, k)
		}
	}
	m.tickets[token] = memWSTicket{
		payload:   payload,
		expiresAt: now.Add(wsTicketTTL),
	}
	return token, nil
}

func (m *MemoryStore) ConsumeWSTicket(_ context.Context, token string) (*WSTicketPayload, bool) {
	if token == "" {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.tickets[token]
	if !ok {
		return nil, false
	}
	delete(m.tickets, token)
	if time.Now().After(entry.expiresAt) {
		return nil, false
	}
	p := entry.payload
	return &p, true
}

func (m *MemoryStore) Health(_ context.Context) (string, error) {
	return "memory-fallback", nil
}

func (m *MemoryStore) Close() error {
	return nil
}

// ==========================================================
// 2. REDIS STORE (UPSTASH / RENDER KEY VALUE)
// ==========================================================

type RedisStore struct {
	client *redis.Client
	ttl    time.Duration
}

func NewRedisStore(ctx context.Context, redisURL string, ttl time.Duration) (*RedisStore, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("invalid REDIS_URL: %w", err)
	}
	client := redis.NewClient(opts)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("redis ping failed: %w", err)
	}

	return &RedisStore{client: client, ttl: ttl}, nil
}

func stateKey(roomCode string) string {
	return fmt.Sprintf("duaan:room:%s:state", roomCode)
}

func channelKey(roomCode string) string {
	return fmt.Sprintf("duaan:room:%s:pubsub", roomCode)
}

func (r *RedisStore) SaveState(ctx context.Context, roomCode string, state json.RawMessage) error {
	return r.client.Set(ctx, stateKey(roomCode), []byte(state), r.ttl).Err()
}

func (r *RedisStore) GetState(ctx context.Context, roomCode string) (json.RawMessage, error) {
	val, err := r.client.Get(ctx, stateKey(roomCode)).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return json.RawMessage(val), nil
}

func (r *RedisStore) Exists(ctx context.Context, roomCode string) (bool, error) {
	n, err := r.client.Exists(ctx, stateKey(roomCode)).Result()
	return n > 0, err
}

func membersKey(roomCode string) string {
	return fmt.Sprintf("duaan:room:%s:members", roomCode)
}

func (r *RedisStore) DeleteState(ctx context.Context, roomCode string) error {
	return r.client.Del(ctx, stateKey(roomCode), membersKey(roomCode)).Err()
}

func (r *RedisStore) SetRoomMembers(ctx context.Context, roomCode, hostUserID, partnerUserID string) error {
	raw, err := json.Marshal(map[string]string{
		"hostUserId":    hostUserID,
		"partnerUserId": partnerUserID,
	})
	if err != nil {
		return err
	}
	return r.client.Set(ctx, membersKey(roomCode), raw, r.ttl).Err()
}

func (r *RedisStore) GetRoomMembers(ctx context.Context, roomCode string) (string, string, bool) {
	raw, err := r.client.Get(ctx, membersKey(roomCode)).Bytes()
	if err != nil {
		return "", "", false
	}
	var m struct {
		HostUserID    string `json:"hostUserId"`
		PartnerUserID string `json:"partnerUserId"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", "", false
	}
	return m.HostUserID, m.PartnerUserID, true
}

func (r *RedisStore) Publish(ctx context.Context, roomCode string, env PubSubEnvelope) error {
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	return r.client.Publish(ctx, channelKey(roomCode), raw).Err()
}

func (r *RedisStore) Subscribe(ctx context.Context, roomCode string, onMessage func(PubSubEnvelope)) func() {
	subCtx, cancel := context.WithCancel(ctx)
	pubsub := r.client.Subscribe(subCtx, channelKey(roomCode))

	go func() {
		defer pubsub.Close()
		ch := pubsub.Channel()
		for {
			select {
			case <-subCtx.Done():
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				var env PubSubEnvelope
				if err := json.Unmarshal([]byte(msg.Payload), &env); err != nil {
					log.Printf("[redis] failed to decode pubsub msg: %v", err)
					continue
				}
				onMessage(env)
			}
		}
	}()

	return cancel
}

func wsTicketKey(token string) string {
	return "duaan:ws:ticket:" + token
}

func (r *RedisStore) IssueWSTicket(ctx context.Context, payload WSTicketPayload) (string, error) {
	token, err := randomTicketToken()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	if err := r.client.Set(ctx, wsTicketKey(token), raw, wsTicketTTL).Err(); err != nil {
		return "", err
	}
	return token, nil
}

func (r *RedisStore) ConsumeWSTicket(ctx context.Context, token string) (*WSTicketPayload, bool) {
	if token == "" {
		return nil, false
	}
	raw, err := r.client.GetDel(ctx, wsTicketKey(token)).Bytes()
	if err != nil {
		return nil, false
	}
	var p WSTicketPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, false
	}
	return &p, true
}

func (r *RedisStore) Health(ctx context.Context) (string, error) {
	if err := r.client.Ping(ctx).Err(); err != nil {
		return "redis-error", err
	}
	return "redis-connected", nil
}

func (r *RedisStore) Close() error {
	return r.client.Close()
}
