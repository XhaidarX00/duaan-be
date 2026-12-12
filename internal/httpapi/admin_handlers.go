package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"duaan-backend/internal/store"
	"duaan-backend/internal/telegram"

	"github.com/jackc/pgx/v5"
)

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) (*telegram.WebAppUser, bool) {
	initData := strings.TrimSpace(r.Header.Get("X-Telegram-Init-Data"))
	if initData == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "autentikasi Telegram initData wajib untuk akses Admin"})
		return nil, false
	}

	tgUser, err := telegram.VerifyInitData(initData, s.cfg.TelegramBotToken)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "initData Telegram tidak valid: " + err.Error()})
		return nil, false
	}

	if s.cfg.TelegramAdminID <= 0 || tgUser.ID != s.cfg.TelegramAdminID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "akses ditolak: hanya Admin terdaftar yang diizinkan"})
		return nil, false
	}

	return tgUser, true
}

func (s *Server) handlePublicGamesCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.pgStore == nil {
		writeJSON(w, http.StatusOK, map[string]any{"games": []store.GameCatalogRecord{}})
		return
	}
	games, err := s.pgStore.ListGamesCatalog(r.Context(), false)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal memuat katalog game"})
		return
	}
	if games == nil {
		games = []store.GameCatalogRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"games": games})
}

func (s *Server) handleAdminGamesRoot(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	if s.pgStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database PostgreSQL tidak aktif"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		games, err := s.pgStore.ListGamesCatalog(r.Context(), true)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal memuat daftar game"})
			return
		}
		if games == nil {
			games = []store.GameCatalogRecord{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"games": games})

	case http.MethodPost:
		var req store.GameCatalogRecord
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "payload JSON tidak valid"})
			return
		}
		req.IsBuiltin = false
		saved, err := s.pgStore.UpsertGameCatalog(r.Context(), req)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"game": saved})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleAdminGamesSubroute(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	if s.pgStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database PostgreSQL tidak aktif"})
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/games/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	gameID := strings.TrimSpace(parts[0])

	// /api/v1/admin/games/{id}/status
	if len(parts) == 2 && parts[1] == "status" {
		if r.Method != http.MethodPatch {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			IsActive bool `json:"isActive"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "payload tidak valid"})
			return
		}
		updated, err := s.pgStore.SetGameActiveStatus(r.Context(), gameID, body.IsActive)
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "game tidak ditemukan"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal mengubah status game"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"game": updated})
		return
	}

	// /api/v1/admin/games/{id}/questions
	if len(parts) == 2 && parts[1] == "questions" {
		switch r.Method {
		case http.MethodGet:
			q := r.URL.Query()
			search := q.Get("search")
			limit, _ := strconv.Atoi(q.Get("limit"))
			offset, _ := strconv.Atoi(q.Get("offset"))
			items, total, err := s.pgStore.ListQuestionsAdmin(r.Context(), gameID, search, limit, offset)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal memuat bank soal"})
				return
			}
			if items == nil {
				items = []store.QuestionRecord{}
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"items": items,
				"total": total,
			})
		case http.MethodPost:
			var rec store.QuestionRecord
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&rec); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "payload soal tidak valid"})
				return
			}
			rec.GameID = gameID
			if strings.TrimSpace(rec.QuestionText) == "" && strings.TrimSpace(rec.MediaURL) == "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "teks soal atau media URL wajib diisi"})
				return
			}
			saved, err := s.pgStore.UpsertQuestionAdmin(r.Context(), rec)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan soal"})
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"question": saved})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}

	// /api/v1/admin/games/{id}
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodPut:
			var req store.GameCatalogRecord
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "payload tidak valid"})
				return
			}
			req.ID = gameID
			saved, err := s.pgStore.UpsertGameCatalog(r.Context(), req)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"game": saved})
		case http.MethodDelete:
			err := s.pgStore.DeleteGameCatalog(r.Context(), gameID)
			if errors.Is(err, pgx.ErrNoRows) {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "game tidak ditemukan"})
				return
			}
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menghapus game"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": gameID})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}

	http.NotFound(w, r)
}

func (s *Server) handleAdminQuestionSubroute(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	if s.pgStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database PostgreSQL tidak aktif"})
		return
	}

	qid := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/admin/questions/"), "/")
	if qid == "" || strings.Contains(qid, "/") {
		http.NotFound(w, r)
		return
	}

	switch r.Method {
	case http.MethodPut:
		var rec store.QuestionRecord
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&rec); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "payload soal tidak valid"})
			return
		}
		rec.ID = qid
		saved, err := s.pgStore.UpsertQuestionAdmin(r.Context(), rec)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal memperbarui soal"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"question": saved})
	case http.MethodDelete:
		err := s.pgStore.DeleteQuestionAdmin(r.Context(), qid)
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "soal tidak ditemukan"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menghapus soal"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": qid})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
