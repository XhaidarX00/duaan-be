package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"duaan-backend/internal/config"
	"duaan-backend/internal/curhat"
	"duaan-backend/internal/llm"
	"duaan-backend/internal/store"
	"duaan-backend/internal/telegram"
	"duaan-backend/internal/ws"
)

type Server struct {
	cfg        config.Config
	hub        *ws.Hub
	stateStore store.RoomStateStore
	pgStore    *store.PostgresStore
	bot        *telegram.Bot
	llm        *llm.Client
	curhat     *curhat.Handler
}

func NewServer(
	cfg config.Config,
	hub *ws.Hub,
	stateStore store.RoomStateStore,
	pgStore *store.PostgresStore,
	bot *telegram.Bot,
	llmClient *llm.Client,
) *Server {
	return &Server{
		cfg:        cfg,
		hub:        hub,
		stateStore: stateStore,
		pgStore:    pgStore,
		bot:        bot,
		llm:        llmClient,
	}
}

func (s *Server) SetCurhatHandler(handler *curhat.Handler) {
	if s != nil {
		s.curhat = handler
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/ws", s.hub.HandleWebSocket)
	mux.HandleFunc("/api/v1/rooms", s.handleRoomsRoot)
	mux.HandleFunc("/api/v1/rooms/", s.handleRoomsSubroute)
	mux.HandleFunc("/api/v1/games", s.handlePublicGamesCatalog)
	mux.HandleFunc("/api/v1/questions/deck", s.handleQuestionsDeck)
	mux.HandleFunc("/api/v1/users/sync", s.handleUserSync)
	mux.HandleFunc("/api/v1/recaps", s.handleRecaps)
	mux.HandleFunc("/api/v1/recaps/telegram-photo", s.handleRecapTelegramPhoto)
	mux.HandleFunc("/api/v1/admin/games", s.handleAdminGamesRoot)
	mux.HandleFunc("/api/v1/admin/games/", s.handleAdminGamesSubroute)
	mux.HandleFunc("/api/v1/admin/questions/", s.handleAdminQuestionSubroute)
	if s.bot != nil {
		mux.HandleFunc("/api/v1/telegram/webhook", s.bot.HandleWebhook)
	}
	if s.curhat != nil {
		s.curhat.RegisterRoutes(mux)
	}
	return s.withCORS(mux)
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && s.cfg.IsOriginAllowed(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		} else if len(s.cfg.AllowedOrigins) == 1 && s.cfg.AllowedOrigins[0] == "*" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Telegram-Init-Data, X-Guest-Id, X-Dev-User-Id")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// resolveRequestUserID mewajibkan header X-Telegram-Init-Data terverifikasi HMAC-SHA256.
// Fallback X-Guest-Id hanya aktif jika DEV_ALLOW_GUEST=true saat pengembangan lokal.
func (s *Server) resolveRequestUserID(r *http.Request) (string, *telegram.WebAppUser, error) {
	rawInitData := strings.TrimSpace(r.Header.Get("X-Telegram-Init-Data"))
	if rawInitData != "" {
		if s.cfg.TelegramBotToken == "" {
			return "", nil, errors.New("TELEGRAM_BOT_TOKEN tidak disetel di server")
		}
		tgUser, err := telegram.VerifyInitData(rawInitData, s.cfg.TelegramBotToken)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("tg:%d", tgUser.ID), tgUser, nil
	}

	if s.cfg.DevAllowGuest {
		guestID := strings.TrimSpace(r.Header.Get("X-Dev-User-Id"))
		if guestID == "" {
			guestID = strings.TrimSpace(r.Header.Get("X-Guest-Id"))
		}
		if guestID != "" {
			if !strings.HasPrefix(guestID, "guest:") && !strings.HasPrefix(guestID, "dev:") {
				guestID = "guest:" + guestID
			}
			return guestID, nil, nil
		}
	}

	return "", nil, errors.New("akses hanya tersedia melalui Telegram Mini App")
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	redisStatus, redisErr := s.stateStore.Health(ctx)
	pgStatus, pgErr := s.pgStore.Health(ctx)

	botStatus := "disabled"
	if s.bot != nil && s.bot.Enabled() {
		botStatus = "enabled"
	}

	statusCode := http.StatusOK
	if redisErr != nil || pgErr != nil {
		statusCode = http.StatusServiceUnavailable
	}

	writeJSON(w, statusCode, map[string]any{
		"status":       "ok",
		"redis":        redisStatus,
		"postgres":     pgStatus,
		"telegram_bot": botStatus,
		"time":         time.Now().UTC().Format(time.RFC3339),
	})
}

var validRoomCodeRe = regexp.MustCompile(`^[A-Z]{5}$`)

const roomCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ"

func generateRoomCode() (string, error) {
	max := big.NewInt(int64(len(roomCodeAlphabet)))
	var b strings.Builder
	b.Grow(5)
	for i := 0; i < 5; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(roomCodeAlphabet[n.Int64()])
	}
	return b.String(), nil
}

func resolveDisplayName(raw string, tgUser *telegram.WebAppUser, fallback string) string {
	name := strings.TrimSpace(raw)
	if name == "" && tgUser != nil {
		name = strings.TrimSpace(tgUser.FirstName)
	}
	if name == "" {
		name = fallback
	}
	if len(name) > 32 {
		name = name[:32]
	}
	return name
}

func (s *Server) ensureUserRecord(ctx context.Context, userID string, tgUser *telegram.WebAppUser, name, color string) {
	if s.pgStore == nil {
		return
	}
	var tgIDPtr *int64
	tgUsername := ""
	if tgUser != nil {
		idCopy := tgUser.ID
		tgIDPtr = &idCopy
		tgUsername = tgUser.Username
	}
	if err := s.pgStore.EnsureUserExists(ctx, userID, tgIDPtr, tgUsername, name, color); err != nil {
		log.Printf("[postgres] ensure user %s failed: %v", userID, err)
	}
}

func (s *Server) handleRoomsRoot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.handleCreateRoom(w, r)
}

func (s *Server) handleRoomsSubroute(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/rooms/"), "/")
	if trimmed == "" {
		if r.Method == http.MethodPost {
			s.handleCreateRoom(w, r)
			return
		}
		http.Error(w, "room code required", http.StatusBadRequest)
		return
	}

	parts := strings.Split(trimmed, "/")
	code := strings.ToUpper(strings.TrimSpace(parts[0]))
	if len(parts) == 1 {
		s.handleRoomLookup(w, r, code)
		return
	}
	if len(parts) == 2 && r.Method == http.MethodPost {
		switch parts[1] {
		case "join":
			s.handleJoinRoom(w, r, code)
			return
		case "leave":
			s.handleLeaveRoom(w, r, code)
			return
		case "ws-ticket":
			s.handleRoomWSTicket(w, r, code)
			return
		}
	}
	http.Error(w, "not found", http.StatusNotFound)
}

func (s *Server) handleRoomLookup(w http.ResponseWriter, r *http.Request, code string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	exists := validRoomCodeRe.MatchString(code) && s.hub.RoomExists(r.Context(), code)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":   code,
		"exists": exists,
	})
}

func (s *Server) handleCreateRoom(w http.ResponseWriter, r *http.Request) {
	userID, tgUser, err := s.resolveRequestUserID(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	var body struct {
		GameID      string `json:"gameId"`
		Mood        string `json:"mood"`
		Status      string `json:"status"`
		DisplayName string `json:"displayName"`
		AvatarColor string `json:"avatarColor"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body)

	gameID := strings.TrimSpace(body.GameID)
	if gameID == "" {
		gameID = "know-me"
	}
	mood := strings.TrimSpace(body.Mood)
	if mood == "" {
		mood = "santai"
	}
	initialStatus := strings.TrimSpace(strings.ToLower(body.Status))
	if initialStatus != "home" {
		initialStatus = "lobby"
	}
	hostName := resolveDisplayName(body.DisplayName, tgUser, "Host")
	avatarColor := strings.TrimSpace(body.AvatarColor)
	if avatarColor == "" {
		avatarColor = "#EF4444"
	}

	s.ensureUserRecord(r.Context(), userID, tgUser, hostName, avatarColor)

	var (
		code       string
		stateBytes []byte
		created    bool
	)
	for attempt := 0; attempt < 10; attempt++ {
		candidate, genErr := generateRoomCode()
		if genErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal membuat kode room"})
			return
		}
		if s.hub.RoomExists(r.Context(), candidate) {
			continue
		}

		initialState := map[string]any{
			"roomCode":           candidate,
			"mode":               "sync",
			"status":             initialStatus,
			"gameId":             gameID,
			"mood":               mood,
			"softTimerEnabled":   true,
			"autoCallEnabled":    false,
			"customQuestions":    []any{},
			"players": map[string]any{
				"host":    map[string]any{"name": hostName, "color": avatarColor, "ready": true},
				"partner": nil,
			},
			"presence": map[string]any{
				"host":    "online",
				"partner": "offline",
			},
			"passActiveRole":     "host",
			"passHandoffPending": false,
			"game":               nil,
			"recap":              nil,
		}
		raw, mErr := json.Marshal(initialState)
		if mErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menyusun state room"})
			return
		}

		if s.pgStore != nil {
			inserted, pgErr := s.pgStore.CreateRoom(r.Context(), store.RoomRecord{
				Code:       candidate,
				GameID:     gameID,
				Mood:       mood,
				HostUserID: userID,
				HostName:   hostName,
				Status:     initialStatus,
				StateJSON:  json.RawMessage(raw),
				ExpiresAt:  time.Now().UTC().Add(24 * time.Hour),
			})
			if pgErr != nil {
				log.Printf("[postgres] create room %s failed: %v", candidate, pgErr)
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan room ke database"})
				return
			}
			if !inserted {
				continue
			}
		}

		code = candidate
		stateBytes = raw
		created = true
		break
	}

	if !created {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menghasilkan kode room unik"})
		return
	}

	if err := s.stateStore.SaveState(r.Context(), code, json.RawMessage(stateBytes)); err != nil {
		log.Printf("[store] save initial state %s failed: %v", code, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan state room"})
		return
	}
	_ = s.stateStore.SetRoomMembers(r.Context(), code, userID, "")

	wsTicket, _ := s.stateStore.IssueWSTicket(r.Context(), store.WSTicketPayload{
		UserID:   userID,
		RoomCode: code,
		Role:     "host",
	})

	writeJSON(w, http.StatusCreated, map[string]any{
		"roomCode": code,
		"role":     "host",
		"wsTicket": wsTicket,
		"state":    json.RawMessage(stateBytes),
	})
}

func (s *Server) handleJoinRoom(w http.ResponseWriter, r *http.Request, code string) {
	if !validRoomCodeRe.MatchString(code) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Kode room harus 5 huruf."})
		return
	}

	userID, tgUser, err := s.resolveRequestUserID(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	var body struct {
		DisplayName string `json:"displayName"`
		AvatarColor string `json:"avatarColor"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body)

	partnerName := resolveDisplayName(body.DisplayName, tgUser, "Pasangan")
	avatarColor := strings.TrimSpace(body.AvatarColor)
	if avatarColor == "" {
		avatarColor = "#3B82F6"
	}

	s.ensureUserRecord(r.Context(), userID, tgUser, partnerName, avatarColor)

	snap, _ := s.stateStore.GetState(r.Context(), code)
	var roomRec *store.RoomRecord
	if s.pgStore != nil {
		var pgErr error
		roomRec, pgErr = s.pgStore.GetRoomByCode(r.Context(), code)
		if pgErr != nil {
			log.Printf("[postgres] get room %s failed: %v", code, pgErr)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal memeriksa room di database"})
			return
		}
		if roomRec == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{
				"error": fmt.Sprintf("Room %s tidak ditemukan atau sudah berakhir.", code),
			})
			return
		}
	} else if len(snap) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": fmt.Sprintf("Room %s tidak ditemukan atau sudah berakhir.", code),
		})
		return
	}

	rawState := snap
	if len(rawState) == 0 && roomRec != nil {
		rawState = roomRec.StateJSON
	}
	if len(rawState) == 0 && roomRec != nil {
		fallbackState := map[string]any{
			"roomCode":           roomRec.Code,
			"mode":               "sync",
			"status":             roomRec.Status,
			"gameId":             roomRec.GameID,
			"mood":               roomRec.Mood,
			"softTimerEnabled":   true,
			"autoCallEnabled":    true,
			"customQuestions":    []any{},
			"players":            map[string]any{"host": map[string]any{"name": roomRec.HostName, "color": "#EF4444", "ready": true}, "partner": nil},
			"presence":           map[string]any{"host": "away", "partner": "offline"},
			"passActiveRole":     "host",
			"passHandoffPending": false,
			"game":               nil,
			"recap":              nil,
		}
		rawState, _ = json.Marshal(fallbackState)
	}

	hostUserID, partnerUserID, _ := s.stateStore.GetRoomMembers(r.Context(), code)
	if roomRec != nil {
		if roomRec.HostUserID != "" {
			hostUserID = roomRec.HostUserID
		}
		if roomRec.PartnerUserID != "" {
			partnerUserID = roomRec.PartnerUserID
		}
	}

	// Host membuka link undangannya sendiri -> kembalikan peran host tanpa mengisi slot partner
	if hostUserID != "" && hostUserID == userID {
		if len(rawState) > 0 {
			_ = s.stateStore.SaveState(r.Context(), code, rawState)
		}
		_ = s.stateStore.SetRoomMembers(r.Context(), code, hostUserID, partnerUserID)
		wsTicket, _ := s.stateStore.IssueWSTicket(r.Context(), store.WSTicketPayload{
			UserID:   userID,
			RoomCode: code,
			Role:     "host",
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"roomCode": code,
			"role":     "host",
			"wsTicket": wsTicket,
			"state":    rawState,
		})
		return
	}

	if partnerUserID != "" && partnerUserID != userID {
		writeJSON(w, http.StatusConflict, map[string]string{
			"error": fmt.Sprintf("Room %s sudah penuh (2/2 pemain).", code),
		})
		return
	}

	var stateMap map[string]any
	if err := json.Unmarshal(rawState, &stateMap); err != nil || stateMap == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "state room tidak valid"})
		return
	}

	players, _ := stateMap["players"].(map[string]any)
	if players == nil {
		players = map[string]any{}
	}
	players["partner"] = map[string]any{
		"name":  partnerName,
		"color": avatarColor,
		"ready": true,
	}
	stateMap["players"] = players

	presence, _ := stateMap["presence"].(map[string]any)
	if presence == nil {
		presence = map[string]any{}
	}
	presence["partner"] = "online"
	stateMap["presence"] = presence
	stateMap["mode"] = "sync"

	updatedBytes, err := json.Marshal(stateMap)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal memperbarui state room"})
		return
	}

	if s.pgStore != nil {
		joined, pgErr := s.pgStore.JoinRoomPartner(r.Context(), code, userID, partnerName, json.RawMessage(updatedBytes))
		if pgErr != nil {
			log.Printf("[postgres] join room %s failed: %v", code, pgErr)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan data join room"})
			return
		}
		if !joined {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": fmt.Sprintf("Room %s sudah penuh atau sudah berakhir.", code),
			})
			return
		}
	}

	if err := s.stateStore.SaveState(r.Context(), code, json.RawMessage(updatedBytes)); err != nil {
		log.Printf("[store] save joined state %s failed: %v", code, err)
	}
	_ = s.stateStore.SetRoomMembers(r.Context(), code, hostUserID, userID)
	s.hub.BroadcastStateSync(r.Context(), code, json.RawMessage(updatedBytes))

	wsTicket, _ := s.stateStore.IssueWSTicket(r.Context(), store.WSTicketPayload{
		UserID:   userID,
		RoomCode: code,
		Role:     "partner",
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"roomCode": code,
		"role":     "partner",
		"wsTicket": wsTicket,
		"state":    json.RawMessage(updatedBytes),
	})
}

func (s *Server) handleRoomWSTicket(w http.ResponseWriter, r *http.Request, code string) {
	if !validRoomCodeRe.MatchString(code) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Kode room harus 5 huruf."})
		return
	}
	userID, _, err := s.resolveRequestUserID(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	hostUserID, partnerUserID, hasMembers := s.stateStore.GetRoomMembers(r.Context(), code)
	if s.pgStore != nil {
		rec, pgErr := s.pgStore.GetRoomByCode(r.Context(), code)
		if pgErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal memeriksa room"})
			return
		}
		if rec == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": fmt.Sprintf("Room %s tidak ditemukan atau sudah berakhir.", code)})
			return
		}
		if rec.HostUserID != "" {
			hostUserID = rec.HostUserID
		}
		partnerUserID = rec.PartnerUserID
		hasMembers = true
	} else if !hasMembers {
		exists, _ := s.stateStore.Exists(r.Context(), code)
		if !exists {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": fmt.Sprintf("Room %s tidak ditemukan atau sudah berakhir.", code)})
			return
		}
	}

	var role string
	switch {
	case hostUserID != "" && hostUserID == userID:
		role = "host"
	case partnerUserID != "" && partnerUserID == userID:
		role = "partner"
	default:
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Kamu tidak terdaftar sebagai anggota room ini."})
		return
	}

	ticket, err := s.stateStore.IssueWSTicket(r.Context(), store.WSTicketPayload{
		UserID:   userID,
		RoomCode: code,
		Role:     role,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menerbitkan tiket WebSocket"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"roomCode": code,
		"role":     role,
		"wsTicket": ticket,
	})
}

func (s *Server) handleLeaveRoom(w http.ResponseWriter, r *http.Request, code string) {
	if !validRoomCodeRe.MatchString(code) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid room code"})
		return
	}
	userID, _, err := s.resolveRequestUserID(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	hostUserID, partnerUserID, _ := s.stateStore.GetRoomMembers(r.Context(), code)
	snap, _ := s.stateStore.GetState(r.Context(), code)
	var roomRec *store.RoomRecord
	if s.pgStore != nil {
		var pgErr error
		roomRec, pgErr = s.pgStore.GetRoomByCode(r.Context(), code)
		if pgErr != nil {
			log.Printf("[postgres] get room %s on leave failed: %v", code, pgErr)
		}
		if roomRec != nil {
			if roomRec.HostUserID != "" {
				hostUserID = roomRec.HostUserID
			}
			partnerUserID = roomRec.PartnerUserID
			if len(snap) == 0 {
				snap = roomRec.StateJSON
			}
		}
	}

	if hostUserID == "" && partnerUserID == "" && len(snap) == 0 && roomRec == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": "none"})
		return
	}

	// 1. Host keluar: promosikan Partner jadi Host baru jika ada, atau tutup room jika solo
	if hostUserID != "" && hostUserID == userID {
		if partnerUserID != "" {
			var stateMap map[string]any
			if len(snap) > 0 {
				_ = json.Unmarshal(snap, &stateMap)
			}
			if stateMap == nil {
				stateMap = map[string]any{"roomCode": code, "mode": "sync", "status": "lobby"}
			}
			players, _ := stateMap["players"].(map[string]any)
			if players == nil {
				players = map[string]any{}
			}
			prevHostName := "Host"
			if oldHost, ok := players["host"].(map[string]any); ok {
				if n, _ := oldHost["name"].(string); strings.TrimSpace(n) != "" {
					prevHostName = strings.TrimSpace(n)
				}
			} else if roomRec != nil && strings.TrimSpace(roomRec.HostName) != "" {
				prevHostName = strings.TrimSpace(roomRec.HostName)
			}

			if partnerObj, ok := players["partner"].(map[string]any); ok && partnerObj != nil {
				partnerObj["ready"] = true
				players["host"] = partnerObj
			} else {
				partnerFallbackName := "Host"
				if roomRec != nil && strings.TrimSpace(roomRec.PartnerName) != "" {
					partnerFallbackName = strings.TrimSpace(roomRec.PartnerName)
				}
				players["host"] = map[string]any{"name": partnerFallbackName, "color": "#3B82F6", "ready": true}
			}
			players["partner"] = nil
			stateMap["players"] = players
			stateMap["presence"] = map[string]any{"host": "online", "partner": "offline"}

			if st, _ := stateMap["status"].(string); st == "playing" {
				stateMap["status"] = "lobby"
				stateMap["game"] = nil
				stateMap["recap"] = nil
			}
			stateMap["passActiveRole"] = "host"
			stateMap["passHandoffPending"] = false

			updatedBytes, mErr := json.Marshal(stateMap)
			if mErr == nil {
				if s.pgStore != nil {
					if _, pErr := s.pgStore.PromotePartnerToHost(r.Context(), code, userID, json.RawMessage(updatedBytes)); pErr != nil {
						log.Printf("[postgres] promote partner to host %s failed: %v", code, pErr)
					}
				}
				_ = s.stateStore.SetRoomMembers(r.Context(), code, partnerUserID, "")
				_ = s.stateStore.SaveState(r.Context(), code, json.RawMessage(updatedBytes))
				s.hub.BroadcastHostPromoted(r.Context(), code, prevHostName, json.RawMessage(updatedBytes))
			}

			writeJSON(w, http.StatusOK, map[string]any{
				"ok":            true,
				"action":        "host_promoted",
				"newHostUserId": partnerUserID,
			})
			return
		}

		if s.pgStore != nil {
			if closeErr := s.pgStore.CloseRoom(r.Context(), code); closeErr != nil {
				log.Printf("[postgres] close room %s failed: %v", code, closeErr)
			}
		}
		_ = s.stateStore.DeleteState(r.Context(), code)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": "closed"})
		return
	}

	// 2. Partner keluar: kosongkan slot partner agar room bisa menerima partner baru
	if partnerUserID != "" && partnerUserID == userID {
		var stateMap map[string]any
		if len(snap) > 0 {
			_ = json.Unmarshal(snap, &stateMap)
		}
		if stateMap != nil {
			players, _ := stateMap["players"].(map[string]any)
			if players == nil {
				players = map[string]any{}
			}
			players["partner"] = nil
			stateMap["players"] = players

			presence, _ := stateMap["presence"].(map[string]any)
			if presence == nil {
				presence = map[string]any{}
			}
			presence["partner"] = "offline"
			stateMap["presence"] = presence

			if st, _ := stateMap["status"].(string); st == "playing" {
				if mode, _ := stateMap["mode"].(string); mode == "sync" {
					stateMap["status"] = "lobby"
					stateMap["game"] = nil
					stateMap["recap"] = nil
				}
			}

			if updatedBytes, mErr := json.Marshal(stateMap); mErr == nil {
				if s.pgStore != nil {
					if _, cErr := s.pgStore.ClearRoomPartner(r.Context(), code, userID, json.RawMessage(updatedBytes)); cErr != nil {
						log.Printf("[postgres] clear partner %s failed: %v", code, cErr)
					}
				}
				_ = s.stateStore.SetRoomMembers(r.Context(), code, hostUserID, "")
				_ = s.stateStore.SaveState(r.Context(), code, json.RawMessage(updatedBytes))
				s.hub.BroadcastStateSync(r.Context(), code, json.RawMessage(updatedBytes))
			}
		} else if s.pgStore != nil {
			_, _ = s.pgStore.ClearRoomPartner(r.Context(), code, userID, nil)
		}

		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": "partner_left"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": "ignored"})
}

func (s *Server) handleUserSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	userID, tgUser, err := s.resolveRequestUserID(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	var body struct {
		DisplayName string `json:"displayName"`
		AvatarColor string `json:"avatarColor"`
		LookupOnly  bool   `json:"lookupOnly"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body)

	isAdmin := tgUser != nil && s.cfg.TelegramAdminID > 0 && tgUser.ID == s.cfg.TelegramAdminID

	if s.pgStore == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"synced":  false,
			"reason":  "postgres_disabled",
			"isAdmin": isAdmin,
			"user": map[string]any{
				"id":               userID,
				"displayName":      strings.TrimSpace(body.DisplayName),
				"avatarColor":      body.AvatarColor,
				"profileCompleted": !body.LookupOnly && strings.TrimSpace(body.DisplayName) != "",
			},
		})
		return
	}

	if body.LookupOnly {
		existing, err := s.pgStore.GetUserByID(r.Context(), userID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal mengambil profil user"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"synced":  existing != nil,
			"isAdmin": isAdmin,
			"user":    existing,
		})
		return
	}

	displayName := strings.TrimSpace(body.DisplayName)
	if displayName == "" && tgUser != nil {
		displayName = strings.TrimSpace(tgUser.FirstName)
	}
	if displayName == "" {
		displayName = "Pemain"
	}
	if len(displayName) > 32 {
		displayName = displayName[:32]
	}

	rec := store.UserRecord{
		ID:               userID,
		DisplayName:      displayName,
		AvatarColor:      strings.TrimSpace(body.AvatarColor),
		ProfileCompleted: true,
	}
	if tgUser != nil {
		tgID := tgUser.ID
		rec.TelegramID = &tgID
		rec.TelegramUsername = tgUser.Username
	}

	saved, err := s.pgStore.UpsertUser(r.Context(), rec)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan profil user"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"synced":  true,
		"isAdmin": isAdmin,
		"user":    saved,
	})
}

func (s *Server) handleRecaps(w http.ResponseWriter, r *http.Request) {
	userID, tgUser, err := s.resolveRequestUserID(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	switch r.Method {
	case http.MethodPost:
		var payload struct {
			store.GameSessionRecord
			PlayedDate string `json:"playedDate"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&payload); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
			return
		}
		if payload.ID == "" || payload.RoomCode == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id and roomCode required"})
			return
		}
		if s.pgStore == nil {
			writeJSON(w, http.StatusAccepted, map[string]any{"saved": false, "reason": "postgres_disabled"})
			return
		}

		// Pastikan baris user ada (terutama bila user langsung main tanpa sempat sync ulang)
		if existing, _ := s.pgStore.GetUserByID(r.Context(), userID); existing == nil {
			fallbackName := "Pemain"
			var tgIDPtr *int64
			tgUsername := ""
			if tgUser != nil {
				if strings.TrimSpace(tgUser.FirstName) != "" {
					fallbackName = strings.TrimSpace(tgUser.FirstName)
				}
				idCopy := tgUser.ID
				tgIDPtr = &idCopy
				tgUsername = tgUser.Username
			}
			_, _ = s.pgStore.UpsertUser(r.Context(), store.UserRecord{
				ID:               userID,
				TelegramID:       tgIDPtr,
				TelegramUsername: tgUsername,
				DisplayName:      fallbackName,
				AvatarColor:      "#EF4444",
				ProfileCompleted: true,
			})
		}

		// Isolasi primary key per user agar Host & Partner sama-sama punya riwayat sendiri tanpa tabrakan ID
		payload.UserID = userID
		if !strings.HasSuffix(payload.ID, ":"+userID) {
			payload.ID = fmt.Sprintf("%s:%s", payload.ID, userID)
		}

		inserted, err := s.pgStore.SaveUserGameSession(r.Context(), payload.GameSessionRecord)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to save recap"})
			return
		}

		var updatedUser *store.UserRecord
		if inserted {
			updatedUser, _ = s.pgStore.RecordUserSessionStats(
				r.Context(),
				userID,
				payload.PointsEarned,
				payload.PlayedDate,
			)
		} else {
			updatedUser, _ = s.pgStore.GetUserByID(r.Context(), userID)
		}

		writeJSON(w, http.StatusCreated, map[string]any{
			"saved":    true,
			"inserted": inserted,
			"id":       payload.ID,
			"user":     updatedUser,
		})

	case http.MethodGet:
		if s.pgStore == nil {
			writeJSON(w, http.StatusOK, map[string]any{"items": []any{}, "source": "disabled"})
			return
		}

		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		items, err := s.pgStore.ListRecentSessions(r.Context(), userID, limit)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to query recaps"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "source": "supabase"})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

var pngMagicHeader = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

func (s *Server) handleRecapTelegramPhoto(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	userID, tgUser, err := s.resolveRequestUserID(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	if tgUser == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"code":  "TELEGRAM_ONLY",
			"error": "Kirim poster ke chat Telegram hanya tersedia melalui Telegram Mini App.",
		})
		return
	}
	if s.bot == nil || !s.bot.Enabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"code":  "BOT_DISABLED",
			"error": "Bot Telegram belum aktif di server.",
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"code":  "INVALID_MULTIPART",
			"error": "Ukuran atau format unggahan poster tidak valid.",
		})
		return
	}

	file, header, err := r.FormFile("photo")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"code":  "PHOTO_REQUIRED",
			"error": "File gambar poster tidak ditemukan.",
		})
		return
	}
	defer file.Close()

	const maxPhotoBytes = 3 << 20
	photoBytes, err := io.ReadAll(io.LimitReader(file, maxPhotoBytes+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"code":  "READ_FAILED",
			"error": "Gagal membaca file gambar poster.",
		})
		return
	}
	if len(photoBytes) == 0 || len(photoBytes) > maxPhotoBytes {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"code":  "INVALID_SIZE",
			"error": "Ukuran gambar poster melebihi batas maksimal 3 MB.",
		})
		return
	}
	if !bytes.HasPrefix(photoBytes, pngMagicHeader) {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"code":  "INVALID_FORMAT",
			"error": "Poster harus berupa gambar PNG yang valid.",
		})
		return
	}

	chatID := tgUser.ID
	needBackfillChatID := false
	if s.pgStore != nil {
		if existing, pgErr := s.pgStore.GetUserByID(r.Context(), userID); pgErr == nil && existing != nil {
			if existing.TelegramChatID != nil && *existing.TelegramChatID != 0 {
				chatID = *existing.TelegramChatID
			} else {
				needBackfillChatID = true
			}
		}
	}

	rawCaption := strings.TrimSpace(r.FormValue("caption"))
	if len(rawCaption) > 300 {
		rawCaption = rawCaption[:300]
	}
	caption := "<b>✨ Date Recap • Duaan</b>\n<i>Simpan ke galeri atau teruskan ke pasanganmu!</i>"
	if rawCaption != "" {
		caption = fmt.Sprintf("<b>✨ Date Recap • Duaan</b>\n%s\n<i>Simpan ke galeri atau teruskan ke pasanganmu!</i>", html.EscapeString(rawCaption))
	}

	filename := "duaan-recap.png"
	if header != nil && strings.TrimSpace(header.Filename) != "" {
		filename = header.Filename
	}

	sendCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := s.bot.SendPhoto(sendCtx, chatID, filename, photoBytes, caption); err != nil {
		if errors.Is(err, telegram.ErrBotCannotReachUser) {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"code":  "BOT_NOT_STARTED",
				"error": "Tekan /start di chat bot terlebih dahulu agar bot dapat mengirim poster ke chat-mu.",
			})
			return
		}
		log.Printf("[httpapi] send recap photo failed for user=%s: %v", userID, err)
		writeJSON(w, http.StatusBadGateway, map[string]string{
			"code":  "SEND_FAILED",
			"error": "Gagal mengirim poster ke Telegram. Coba lagi sebentar.",
		})
		return
	}

	if needBackfillChatID && s.pgStore != nil {
		_ = s.pgStore.SetUserTelegramChatID(r.Context(), userID, chatID)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"sent": true,
	})
}

func defaultDeckCount(gameID string) int {
	switch gameID {
	case "know-me", "iq-duel":
		return 5
	case "truth-or-dare":
		return 10
	default:
		return 6
	}
}

func appendUniqueQuestions(dst, extra []store.QuestionRecord, limit int) []store.QuestionRecord {
	seen := make(map[string]bool, len(dst))
	for _, q := range dst {
		seen[q.ID] = true
	}
	for _, q := range extra {
		if len(dst) >= limit {
			break
		}
		if seen[q.ID] {
			continue
		}
		seen[q.ID] = true
		dst = append(dst, q)
	}
	return dst
}

func (s *Server) pickBankDeck(ctx context.Context, gameID, mood string, count int) ([]store.QuestionRecord, error) {
	if s.pgStore == nil {
		return nil, nil
	}
	if gameID == "truth-or-dare" {
		truthTarget := (count + 1) / 2
		dareTarget := count - truthTarget
		if truthTarget < 1 {
			truthTarget = 1
		}
		if dareTarget < 1 {
			dareTarget = 1
		}
		truths, errT := s.pgStore.PickQuestionsFromBank(ctx, gameID, mood, "truth", truthTarget)
		if errT != nil {
			return nil, errT
		}
		if len(truths) < truthTarget {
			extraT, err := s.pgStore.PickQuestionsFromBank(ctx, gameID, "", "truth", truthTarget)
			if err == nil {
				truths = appendUniqueQuestions(truths, extraT, truthTarget)
			}
		}
		dares, errD := s.pgStore.PickQuestionsFromBank(ctx, gameID, mood, "dare", dareTarget)
		if errD != nil {
			return nil, errD
		}
		if len(dares) < dareTarget {
			extraD, err := s.pgStore.PickQuestionsFromBank(ctx, gameID, "", "dare", dareTarget)
			if err == nil {
				dares = appendUniqueQuestions(dares, extraD, dareTarget)
			}
		}
		return append(truths, dares...), nil
	}
	items, err := s.pgStore.PickQuestionsFromBank(ctx, gameID, mood, "", count)
	if err != nil {
		return nil, err
	}
	if len(items) < count && mood != "" && gameID != "iq-duel" {
		extra, extraErr := s.pgStore.PickQuestionsFromBank(ctx, gameID, "", "", count)
		if extraErr == nil {
			items = appendUniqueQuestions(items, extra, count)
		}
	}
	return items, nil
}

func (s *Server) handleQuestionsDeck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if _, _, err := s.resolveRequestUserID(r); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	var body struct {
		GameID      string `json:"gameId"`
		Mood        string `json:"mood"`
		Description string `json:"description"`
		Count       int    `json:"count"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "payload tidak valid"})
		return
	}

	gameID := strings.TrimSpace(body.GameID)
	switch gameID {
	case "know-me", "honest-cards", "truth-or-dare", "love-match", "iq-duel":
	default:
		if s.pgStore != nil {
			gameMeta, gErr := s.pgStore.GetGameCatalogByID(r.Context(), gameID)
			if gErr == nil && gameMeta != nil && gameMeta.IsActive {
				count := body.Count
				if count <= 0 {
					count = gameMeta.Rounds
				}
				if count <= 0 {
					count = 5
				}
				items, qErr := s.pgStore.ListRandomDbQuestions(r.Context(), gameID, count)
				if qErr != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal mengambil soal game"})
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"source": "dbgame",
					"items":  items,
				})
				return
			}
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "gameId tidak mendukung dek soal"})
		return
	}

	mood := strings.TrimSpace(body.Mood)
	if mood == "" {
		mood = "santai"
	}
	count := body.Count
	if count <= 0 {
		count = defaultDeckCount(gameID)
	} else if count > 20 {
		count = 20
	}
	desc := strings.TrimSpace(body.Description)
	if len(desc) > 200 {
		desc = desc[:200]
	}

	// Hanya panggil LLM jika deskripsi diisi DAN game termasuk 4 game yang mendukung AI/LLM
	llmAllowed := gameID == "know-me" || gameID == "honest-cards" || gameID == "truth-or-dare" || gameID == "love-match"
	if llmAllowed && desc != "" && s.llm != nil && s.llm.Enabled() {
		genCtx, cancel := context.WithTimeout(r.Context(), 65*time.Second)
		items, err := s.llm.GenerateQuestions(genCtx, llm.GenerateRequest{
			GameID:      gameID,
			Mood:        mood,
			Description: desc,
			Count:       count,
		})
		cancel()

		if err == nil && len(items) > 0 {
			if s.pgStore != nil {
				if saveErr := s.pgStore.SaveGeneratedQuestions(r.Context(), items); saveErr != nil {
					log.Printf("[postgres] save AI questions failed: %v", saveErr)
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"source": "ai",
				"items":  items,
			})
			return
		}
		log.Printf("[llm] generate questions failed (%v), fallback to postgres bank", err)
	}

	items, err := s.pickBankDeck(r.Context(), gameID, mood, count)
	if err != nil {
		log.Printf("[postgres] pick questions failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal mengambil bank soal"})
		return
	}

	fallbackMsg := ""
	if desc != "" {
		if s.llm == nil || !s.llm.Enabled() {
			fallbackMsg = "Generator AI belum aktif di server, memakai bank soal pilihan."
		} else {
			fallbackMsg = "AI sedang sibuk atau kuota habis, memakai bank soal pilihan."
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"source":   "bank",
		"fallback": desc != "",
		"message":  fallbackMsg,
		"items":    items,
	})
}
