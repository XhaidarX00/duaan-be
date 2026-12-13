package curhat

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	ticketTTL       = 30 * time.Second
	summaryTTL      = 30 * 24 * time.Hour
	dailyCounterTTL = 48 * time.Hour
	maxFeedbackDay  = 3
)

var wibZone = time.FixedZone("WIB", 7*3600)

type TicketPayload struct {
	UserID   string `json:"userId"`
	UserName string `json:"userName"`
	Topic    string `json:"topic"`
}

type MemorySummary struct {
	Summary   string `json:"summary"`
	LastTopic string `json:"lastTopic"`
	UpdatedAt string `json:"updatedAt"`
}

// Store mengelola tiket WS, kuota harian WIB, ringkasan memori sesi, dan limit feedback.
// Menggunakan Redis jika tersedia, atau fallback in-memory yang thread-safe saat dev lokal.
type Store struct {
	rdb *redis.Client

	mu       sync.Mutex
	tickets  map[string]memTicket
	quotas   map[string]int
	feedback map[string]int
	summary  map[string]MemorySummary
}

type memTicket struct {
	payload   TicketPayload
	expiresAt time.Time
}

func NewStore(ctx context.Context, redisURL string) *Store {
	s := &Store{
		tickets:  make(map[string]memTicket),
		quotas:   make(map[string]int),
		feedback: make(map[string]int),
		summary:  make(map[string]MemorySummary),
	}
	if redisURL != "" {
		if opt, err := redis.ParseURL(redisURL); err == nil {
			client := redis.NewClient(opt)
			pingCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			if err := client.Ping(pingCtx).Err(); err == nil {
				s.rdb = client
			} else {
				_ = client.Close()
			}
		}
	}
	return s
}

func (s *Store) Close() {
	if s != nil && s.rdb != nil {
		_ = s.rdb.Close()
	}
}

func todayWIB() string {
	return time.Now().In(wibZone).Format("2006-01-02")
}

func randomToken(nBytes int) string {
	buf := make([]byte, nBytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func (s *Store) IssueTicket(ctx context.Context, payload TicketPayload) (string, error) {
	token := randomToken(24)
	if s.rdb != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		if err := s.rdb.Set(ctx, "curhat:ticket:"+token, raw, ticketTTL).Err(); err != nil {
			return "", err
		}
		return token, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.tickets {
		if now.After(v.expiresAt) {
			delete(s.tickets, k)
		}
	}
	s.tickets[token] = memTicket{payload: payload, expiresAt: now.Add(ticketTTL)}
	return token, nil
}

// ConsumeTicket mengambil dan langsung menghapus tiket (sekali pakai).
func (s *Store) ConsumeTicket(ctx context.Context, token string) (*TicketPayload, bool) {
	if token == "" {
		return nil, false
	}
	if s.rdb != nil {
		raw, err := s.rdb.GetDel(ctx, "curhat:ticket:"+token).Bytes()
		if err != nil {
			return nil, false
		}
		var p TicketPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, false
		}
		return &p, true
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.tickets[token]
	if !ok {
		return nil, false
	}
	delete(s.tickets, token)
	if time.Now().After(item.expiresAt) {
		return nil, false
	}
	p := item.payload
	return &p, true
}

func (s *Store) GetUsedQuotaSec(ctx context.Context, userID string) int {
	key := fmt.Sprintf("curhat:quota:%s:%s", userID, todayWIB())
	if s.rdb != nil {
		val, err := s.rdb.Get(ctx, key).Int()
		if err != nil {
			return 0
		}
		return val
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quotas[key]
}

func (s *Store) AddUsedQuotaSec(ctx context.Context, userID string, deltaSec int) int {
	if deltaSec <= 0 {
		return s.GetUsedQuotaSec(ctx, userID)
	}
	key := fmt.Sprintf("curhat:quota:%s:%s", userID, todayWIB())
	if s.rdb != nil {
		val, err := s.rdb.IncrBy(ctx, key, int64(deltaSec)).Result()
		if err == nil {
			_ = s.rdb.Expire(ctx, key, dailyCounterTTL).Err()
			return int(val)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quotas[key] += deltaSec
	return s.quotas[key]
}

func (s *Store) GetSummary(ctx context.Context, userID string) *MemorySummary {
	key := "curhat:sum:" + userID
	if s.rdb != nil {
		raw, err := s.rdb.Get(ctx, key).Bytes()
		if err != nil {
			return nil
		}
		var m MemorySummary
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil
		}
		if m.Summary == "" {
			return nil
		}
		return &m
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.summary[key]
	if !ok || m.Summary == "" {
		return nil
	}
	cp := m
	return &cp
}

func (s *Store) SaveSummary(ctx context.Context, userID string, m MemorySummary) error {
	key := "curhat:sum:" + userID
	if m.UpdatedAt == "" {
		m.UpdatedAt = time.Now().In(wibZone).Format(time.RFC3339)
	}
	if s.rdb != nil {
		raw, err := json.Marshal(m)
		if err != nil {
			return err
		}
		return s.rdb.Set(ctx, key, raw, summaryTTL).Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.summary[key] = m
	return nil
}

func (s *Store) DeleteSummary(ctx context.Context, userID string) error {
	key := "curhat:sum:" + userID
	if s.rdb != nil {
		return s.rdb.Del(ctx, key).Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.summary, key)
	return nil
}

func (s *Store) GetFeedbackCountToday(ctx context.Context, userID string) int {
	key := fmt.Sprintf("curhat:fb:%s:%s", userID, todayWIB())
	if s.rdb != nil {
		val, err := s.rdb.Get(ctx, key).Int()
		if err != nil {
			return 0
		}
		return val
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.feedback[key]
}

func (s *Store) IncrFeedbackCountToday(ctx context.Context, userID string) int {
	key := fmt.Sprintf("curhat:fb:%s:%s", userID, todayWIB())
	if s.rdb != nil {
		val, err := s.rdb.Incr(ctx, key).Result()
		if err == nil {
			_ = s.rdb.Expire(ctx, key, dailyCounterTTL).Err()
			return int(val)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.feedback[key]++
	return s.feedback[key]
}
