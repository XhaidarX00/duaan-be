package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"duaan-backend/internal/config"
	"duaan-backend/internal/store"

	"github.com/gorilla/websocket"
)

func TestHandleWebSocketRequiresValidTicket(t *testing.T) {
	cfg := config.Config{AllowedOrigins: []string{"*"}, RoomTTL: 5 * time.Minute}
	mem := store.NewMemoryStore(cfg.RoomTTL)
	hub := NewHub(cfg, mem, nil)

	srv := httptest.NewServer(http.HandlerFunc(hub.HandleWebSocket))
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	// 1. Tanpa ticket -> ditolak HTTP 401
	_, resp, err := websocket.DefaultDialer.Dial(wsBase+"?room=ABCDE&role=host", nil)
	if err == nil {
		t.Fatalf("expected handshake error without ticket")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized, got %+v", resp)
	}

	// 2. Ticket palsu -> ditolak HTTP 401
	_, respBad, errBad := websocket.DefaultDialer.Dial(wsBase+"?ticket=invalid-token", nil)
	if errBad == nil {
		t.Fatalf("expected handshake error with invalid ticket")
	}
	if respBad == nil || respBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized for invalid ticket, got %+v", respBad)
	}
}

func TestHandleWebSocketTicketSingleUseAndHostPromotion(t *testing.T) {
	cfg := config.Config{AllowedOrigins: []string{"*"}, RoomTTL: 5 * time.Minute}
	mem := store.NewMemoryStore(cfg.RoomTTL)
	hub := NewHub(cfg, mem, nil)

	initialState := json.RawMessage(`{"roomCode":"ABCDE","mode":"sync","status":"lobby","players":{"host":{"name":"Dika"},"partner":{"name":"Nadya"}}}`)
	if err := mem.SaveState(context.Background(), "ABCDE", initialState); err != nil {
		t.Fatalf("save state: %v", err)
	}

	ticket, err := mem.IssueWSTicket(context.Background(), store.WSTicketPayload{
		UserID:   "guest:nadya",
		RoomCode: "ABCDE",
		Role:     "partner",
	})
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(hub.HandleWebSocket))
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"?ticket="+ticket, nil)
	if err != nil {
		t.Fatalf("dial with valid ticket failed: %v", err)
	}
	defer conn.Close()

	// Ticket sekali pakai: koneksi ulang memakai ticket yang sama harus gagal
	_, respReuse, errReuse := websocket.DefaultDialer.Dial(wsBase+"?ticket="+ticket, nil)
	if errReuse == nil || respReuse == nil || respReuse.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on reused ticket, got err=%v resp=%+v", errReuse, respReuse)
	}

	// Baca STATE_SYNC awal
	var firstMsg struct {
		Type string `json:"type"`
	}
	if err := conn.ReadJSON(&firstMsg); err != nil || firstMsg.Type != "STATE_SYNC" {
		t.Fatalf("expected initial STATE_SYNC, got err=%v msg=%+v", err, firstMsg)
	}

	// Promosikan partner aktif menjadi host
	promotedState := json.RawMessage(`{"roomCode":"ABCDE","mode":"sync","status":"lobby","players":{"host":{"name":"Nadya"},"partner":null}}`)
	hub.BroadcastHostPromoted(context.Background(), "ABCDE", "Dika", promotedState)

	var promotedMsg struct {
		Type             string `json:"type"`
		PreviousHostName string `json:"previousHostName"`
	}
	if err := conn.ReadJSON(&promotedMsg); err != nil {
		t.Fatalf("read HOST_PROMOTED: %v", err)
	}
	if promotedMsg.Type != "HOST_PROMOTED" || promotedMsg.PreviousHostName != "Dika" {
		t.Fatalf("unexpected HOST_PROMOTED payload: %+v", promotedMsg)
	}
	if !hub.hasLocalHost("ABCDE") {
		t.Fatalf("expected partner client to be promoted to local host")
	}
}
