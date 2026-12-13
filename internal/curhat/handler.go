package curhat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/genai"

	"duaan-backend/internal/config"
	"duaan-backend/internal/telegram"
)

type wsOutbound struct {
	msgType int
	data    []byte
}

type Handler struct {
	cfg      config.Config
	ai       *genai.Client
	loader   *ContextLoader
	store    *Store
	pgPool   *pgxpool.Pool
	upgrader websocket.Upgrader
}

func NewHandler(ctx context.Context, cfg config.Config, pgPool *pgxpool.Pool) (*Handler, error) {
	if strings.TrimSpace(cfg.GeminiAPIKey) == "" {
		return nil, nil
	}

	loader, err := NewContextLoader()
	if err != nil {
		return nil, fmt.Errorf("init curhat context loader: %w", err)
	}

	ai, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:      cfg.GeminiAPIKey,
		Backend:     genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{APIVersion: "v1beta"},
	})
	if err != nil {
		return nil, fmt.Errorf("init genai client: %w", err)
	}

	return &Handler{
		cfg:    cfg,
		ai:     ai,
		loader: loader,
		store:  NewStore(ctx, cfg.RedisURL),
		pgPool: pgPool,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  8192,
			WriteBufferSize: 16384,
			CheckOrigin: func(r *http.Request) bool {
				return cfg.IsOriginAllowed(r.Header.Get("Origin"))
			},
		},
	}, nil
}

func (h *Handler) Enabled() bool {
	return h != nil && h.ai != nil
}

func (h *Handler) Close() {
	if h != nil && h.store != nil {
		h.store.Close()
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	if h == nil {
		return
	}
	mux.HandleFunc("/api/v1/curhat/status", h.HandleStatus)
	mux.HandleFunc("/api/v1/curhat/memory", h.HandleMemory)
	mux.HandleFunc("/api/v1/curhat/feedback", h.HandleFeedback)
	mux.HandleFunc("/api/v1/curhat/ticket", h.HandleTicket)
	mux.HandleFunc("/ws/curhat", h.HandleWS)
}

func (h *Handler) resolveAuthUser(r *http.Request) (string, string, error) {
	rawInitData := strings.TrimSpace(r.Header.Get("X-Telegram-Init-Data"))
	if rawInitData != "" {
		if h.cfg.TelegramBotToken == "" {
			return "", "", errors.New("TELEGRAM_BOT_TOKEN tidak disetel")
		}
		tgUser, err := telegram.VerifyInitData(rawInitData, h.cfg.TelegramBotToken)
		if err != nil {
			return "", "", err
		}
		return fmt.Sprintf("tg:%d", tgUser.ID), strings.TrimSpace(tgUser.FirstName), nil
	}

	if h.cfg.DevAllowGuest {
		devID := strings.TrimSpace(r.Header.Get("X-Dev-User-Id"))
		if devID == "" {
			devID = strings.TrimSpace(r.Header.Get("X-Guest-Id"))
		}
		if devID != "" {
			if !strings.HasPrefix(devID, "dev:") && !strings.HasPrefix(devID, "guest:") {
				devID = "dev:" + devID
			}
			return devID, "Teman", nil
		}
	}

	return "", "", errors.New("akses hanya tersedia melalui Telegram Mini App")
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func (h *Handler) HandleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	userID, _, err := h.resolveAuthUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	used := h.store.GetUsedQuotaSec(r.Context(), userID)
	remaining := h.cfg.CurhatDailyQuotaSec - used
	if remaining < 0 {
		remaining = 0
	}
	mem := h.store.GetSummary(r.Context(), userID)
	if mem != nil && mem.LastTopic != "" {
		mem.LastTopic = NormalizeTopic(mem.LastTopic)
	}
	fbCount := h.store.GetFeedbackCountToday(r.Context(), userID)

	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":            h.Enabled(),
		"dailyQuotaSec":      h.cfg.CurhatDailyQuotaSec,
		"sessionMaxSec":      h.cfg.CurhatSessionMaxSec,
		"usedQuotaSec":       used,
		"remainingQuotaSec":  remaining,
		"memory":             mem,
		"feedbackCountToday": fbCount,
		"feedbackLimitToday": maxFeedbackDay,
	})
}

func (h *Handler) HandleMemory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	userID, _, err := h.resolveAuthUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	if err := h.store.DeleteSummary(r.Context(), userID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menghapus memori"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": true})
}

func (h *Handler) HandleFeedback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	userID, _, err := h.resolveAuthUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	if h.store.GetFeedbackCountToday(r.Context(), userID) >= maxFeedbackDay {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "Batas 3 masukan hari ini sudah tercapai.",
		})
		return
	}

	var body struct {
		Rating    *int     `json:"rating"`
		Tags      []string `json:"tags"`
		Message   string   `json:"message"`
		LastTopic string   `json:"lastTopic"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "payload tidak valid"})
		return
	}

	msg := strings.TrimSpace(body.Message)
	if len([]rune(msg)) > 500 {
		msg = string([]rune(msg)[:500])
	}
	cleanTags := make([]string, 0, len(body.Tags))
	for _, t := range body.Tags {
		t = strings.TrimSpace(t)
		if t != "" && len(t) <= 40 && len(cleanTags) < 6 {
			cleanTags = append(cleanTags, t)
		}
	}
	if body.Rating != nil && (*body.Rating < 1 || *body.Rating > 5) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "rating harus antara 1 sampai 5"})
		return
	}
	if body.Rating == nil && len(cleanTags) == 0 && msg == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "isi minimal rating, tag, atau pesan"})
		return
	}

	lastTopic := strings.TrimSpace(body.LastTopic)
	if lastTopic != "" {
		lastTopic = NormalizeTopic(lastTopic)
	}

	if h.pgPool != nil {
		const q = `
INSERT INTO curhat_feedback (user_id, rating, tags, message, last_topic)
VALUES ((SELECT id FROM users WHERE id = NULLIF($1, '')), $2, $3, $4, $5);
`
		if _, err := h.pgPool.Exec(r.Context(), q, userID, body.Rating, cleanTags, msg, lastTopic); err != nil {
			log.Printf("[curhat] gagal simpan feedback user=%s: %v", userID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan masukan"})
			return
		}
	}

	newCount := h.store.IncrFeedbackCountToday(r.Context(), userID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"saved":              true,
		"feedbackCountToday": newCount,
		"feedbackLimitToday": maxFeedbackDay,
	})
}

func (h *Handler) HandleTicket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !h.Enabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Ruang Curhat AI belum aktif"})
		return
	}

	userID, userName, err := h.resolveAuthUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	used := h.store.GetUsedQuotaSec(r.Context(), userID)
	remaining := h.cfg.CurhatDailyQuotaSec - used
	if remaining <= 0 {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":             "Kuota harian Ruang Curhat sudah habis.",
			"remainingQuotaSec": 0,
		})
		return
	}

	var body struct {
		Topic string `json:"topic"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&body)
	topic := NormalizeTopic(body.Topic)

	ticket, err := h.store.IssueTicket(r.Context(), TicketPayload{
		UserID:   userID,
		UserName: userName,
		Topic:    topic,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal membuat tiket panggilan"})
		return
	}

	maxDur := h.cfg.CurhatSessionMaxSec
	if remaining < maxDur {
		maxDur = remaining
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ticket":            ticket,
		"maxDurationSec":    maxDur,
		"remainingQuotaSec": remaining,
	})
}

func (h *Handler) HandleWS(w http.ResponseWriter, r *http.Request) {
	if !h.Enabled() {
		http.Error(w, "curhat disabled", http.StatusServiceUnavailable)
		return
	}

	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	tp, ok := h.store.ConsumeTicket(r.Context(), ticket)
	if !ok {
		http.Error(w, "invalid or expired ticket", http.StatusUnauthorized)
		return
	}

	used := h.store.GetUsedQuotaSec(r.Context(), tp.UserID)
	remaining := h.cfg.CurhatDailyQuotaSec - used
	if remaining <= 0 {
		http.Error(w, "daily quota exhausted", http.StatusTooManyRequests)
		return
	}
	maxDurSec := h.cfg.CurhatSessionMaxSec
	if remaining < maxDurSec {
		maxDurSec = remaining
	}

	clientWS, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[curhat] ws upgrade gagal: %v", err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(maxDurSec)*time.Second)
	defer cancel()

	// Dedicated writePump agar tidak pernah terjadi concurrent write panic + menjaga koneksi tetap hidup di Render
	outCh := make(chan wsOutbound, 128)
	writeDone := make(chan struct{})
	var (
		outMu     sync.Mutex
		outClosed bool
	)
	closeOut := func() {
		outMu.Lock()
		if !outClosed {
			outClosed = true
			close(outCh)
		}
		outMu.Unlock()
	}
	sendJSON := func(v any) {
		raw, err := json.Marshal(v)
		if err != nil {
			return
		}
		outMu.Lock()
		if !outClosed {
			select {
			case outCh <- wsOutbound{msgType: websocket.TextMessage, data: raw}:
			default:
			}
		}
		outMu.Unlock()
	}
	sendBinary := func(b []byte) {
		cp := make([]byte, len(b))
		copy(cp, b)
		outMu.Lock()
		if !outClosed {
			select {
			case outCh <- wsOutbound{msgType: websocket.BinaryMessage, data: cp}:
			default:
			}
		}
		outMu.Unlock()
	}

	go func() {
		defer close(writeDone)
		defer clientWS.Close()
		pingTicker := time.NewTicker(25 * time.Second)
		defer pingTicker.Stop()

		for {
			select {
			case msg, ok := <-outCh:
				_ = clientWS.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if !ok {
					_ = clientWS.WriteMessage(websocket.CloseMessage, []byte{})
					return
				}
				if err := clientWS.WriteMessage(msg.msgType, msg.data); err != nil {
					cancel()
					return
				}
			case <-pingTicker.C:
				_ = clientWS.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := clientWS.WriteMessage(websocket.PingMessage, nil); err != nil {
					cancel()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	// Susun system prompt dinamis sesuai topik + memori sesi sebelumnya
	topicID := NormalizeTopic(tp.Topic)
	var prevSummary string
	if prev := h.store.GetSummary(ctx, tp.UserID); prev != nil {
		prevSummary = prev.Summary
	}
	sysPrompt := h.loader.BuildSystemPrompt(topicID, tp.UserName, prevSummary)

	session, err := h.ai.Live.Connect(ctx, h.cfg.GeminiLiveModel, &genai.LiveConnectConfig{
		ResponseModalities: []genai.Modality{genai.ModalityAudio},
		SystemInstruction:  genai.NewContentFromText(sysPrompt, genai.RoleUser),
		SpeechConfig: &genai.SpeechConfig{
			VoiceConfig: &genai.VoiceConfig{
				PrebuiltVoiceConfig: &genai.PrebuiltVoiceConfig{VoiceName: h.cfg.GeminiLiveVoice},
			},
		},
		InputAudioTranscription:  &genai.AudioTranscriptionConfig{},
		OutputAudioTranscription: &genai.AudioTranscriptionConfig{},
	})
	if err != nil {
		log.Printf("[curhat] gemini live connect gagal: %v", err)
		sendJSON(map[string]any{"type": "error", "message": "Gagal menyambung ke layanan suara AI."})
		closeOut()
		<-writeDone
		return
	}
	defer session.Close()

	startedAt := time.Now()
	sessionID := fmt.Sprintf("curhat-%d", startedAt.UnixMilli())
	sendJSON(map[string]any{
		"type":              "ready",
		"sessionId":         sessionID,
		"maxDurationSec":    maxDurSec,
		"remainingQuotaSec": remaining,
		"topic":             topicID,
	})

	var (
		sendMu       sync.Mutex
		aiTextBuf    strings.Builder
		aiTextLock   sync.Mutex
		quotaMu      sync.Mutex
		recordedSec  int
		summaryOnce  sync.Once
		recapOnce    sync.Once
	)

	// flushQuota menyimpan delta detik yang belum tercatat ke Redis/store
	// agar kuota terupdate secara realtime dan akurat sebelum koneksi ditutup.
	flushQuota := func(final bool) int {
		quotaMu.Lock()
		defer quotaMu.Unlock()

		elapsed := int(time.Since(startedAt).Seconds())
		if final && elapsed < 1 {
			elapsed = 1
		}
		if elapsed > maxDurSec {
			elapsed = maxDurSec
		}

		delta := elapsed - recordedSec
		var totalUsed int
		if delta > 0 {
			bgCtx, bgCancel := context.WithTimeout(context.Background(), 5*time.Second)
			totalUsed = h.store.AddUsedQuotaSec(bgCtx, tp.UserID, delta)
			bgCancel()
			recordedSec += delta
		} else {
			bgCtx, bgCancel := context.WithTimeout(context.Background(), 3*time.Second)
			totalUsed = h.store.GetUsedQuotaSec(bgCtx, tp.UserID)
			bgCancel()
		}

		rem := h.cfg.CurhatDailyQuotaSec - totalUsed
		if rem < 0 {
			rem = 0
		}
		if final {
			log.Printf("[curhat] sesi selesai user=%s durasi=%ds total_hari_ini=%ds sisa=%ds", tp.UserID, elapsed, totalUsed, rem)
			recapOnce.Do(func() {
				h.saveCurhatHistoryRecord(tp.UserID, tp.UserName, topicID, sessionID, startedAt, elapsed)
			})
		}
		return rem
	}

	saveSummary := func() {
		summaryOnce.Do(func() {
			aiTextLock.Lock()
			transcript := strings.TrimSpace(aiTextBuf.String())
			aiTextLock.Unlock()
			if len(transcript) >= 30 {
				bgCtx, bgCancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer bgCancel()
				h.summarizeAndSave(bgCtx, tp.UserID, topicID, transcript)
			}
		})
	}

	// Sinkronisasi kuota inkremental setiap 10 detik selama sesi berlangsung
	quotaStopCh := make(chan struct{})
	var stopQuotaOnce sync.Once
	stopQuotaTicker := func() {
		stopQuotaOnce.Do(func() { close(quotaStopCh) })
	}
	defer stopQuotaTicker()

	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				rem := flushQuota(false)
				sendJSON(map[string]any{
					"type":              "quota_sync",
					"remainingQuotaSec": rem,
				})
			case <-quotaStopCh:
				return
			case <-ctx.Done():
				return
			}
		}
	}()

	// Pemicu sapaan awal AI tepat setelah koneksi siap (sebelum audio realtime mengalir)
	sendMu.Lock()
	if greetErr := session.SendClientContent(genai.LiveClientContentInput{
		Turns: []*genai.Content{
			genai.NewContentFromText(
				"[SISTEM: Panggilan baru saja tersambung. Langsung buka percakapan dengan hangat dan singkat sesuai SAPAAN AWAL sekarang.]",
				genai.RoleUser,
			),
		},
		TurnComplete: genai.Ptr(true),
	}); greetErr != nil {
		log.Printf("[curhat] kirim pemicu sapaan awal gagal: %v", greetErr)
	}
	sendMu.Unlock()

	// Timer peringatan & sinyal penutup pada 30 detik terakhir sebelum batas sesi
	var warnTimer *time.Timer
	if maxDurSec > 35 {
		warnTimer = time.AfterFunc(time.Duration(maxDurSec-30)*time.Second, func() {
			sendJSON(map[string]any{"type": "warning_30s", "remainingSec": 30})
			if ctx.Err() != nil {
				return
			}
			sendMu.Lock()
			if ctx.Err() == nil {
				_ = session.SendRealtimeInput(genai.LiveRealtimeInput{
					Text: "[SISTEM: Sisa waktu panggilan tinggal sekitar 30 detik lagi. Segera tutup obrolan dengan sangat singkat dan tenang (1-2 kalimat) sesuai pola Penutup Sesi tanpa membuka topik baru.]",
				})
			}
			sendMu.Unlock()
		})
		defer warnTimer.Stop()
	}

	// Safety net bila keluar lewat panic/jalur tak terduga
	defer func() {
		stopQuotaTicker()
		flushQuota(true)
		saveSummary()
	}()

	// Goroutine pembaca PCM 16kHz dari Mini App -> Gemini Live
	clientWS.SetReadLimit(256 * 1024)
	_ = clientWS.SetReadDeadline(time.Now().Add(60 * time.Second))
	clientWS.SetPongHandler(func(string) error {
		_ = clientWS.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	go func() {
		defer cancel()
		for {
			msgType, data, err := clientWS.ReadMessage()
			if err != nil {
				return
			}
			_ = clientWS.SetReadDeadline(time.Now().Add(60 * time.Second))
			if msgType != websocket.BinaryMessage || len(data) == 0 {
				continue
			}
			sendMu.Lock()
			err = session.SendRealtimeInput(genai.LiveRealtimeInput{
				Audio: &genai.Blob{Data: data, MIMEType: "audio/pcm;rate=16000"},
			})
			sendMu.Unlock()
			if err != nil {
				return
			}
		}
	}()

	// Loop penerima dari Gemini Live -> Mini App (Audio PCM 24kHz + Subtitle AI-Only + Guardrail Krisis RAM-only)
	var inputWindow string
	crisisSent := make(map[string]bool)

	for {
		msg, err := session.Receive()
		if err != nil {
			break
		}

		if msg.GoAway != nil {
			sendJSON(map[string]any{"type": "go_away", "message": "Sesi suara perlu disambung ulang sebentar lagi."})
		}

		if sc := msg.ServerContent; sc != nil {
			if sc.Interrupted {
				inputWindow = ""
				sendJSON(map[string]any{"type": "interrupted"})
			}
			if sc.TurnComplete {
				inputWindow = ""
				sendJSON(map[string]any{"type": "turn_complete"})
			}
			// Guardrail krisis di RAM saja (tidak disimpan atau dikirim sebagai subtitle)
			if sc.InputTranscription != nil && sc.InputTranscription.Text != "" {
				inputWindow = strings.TrimSpace(inputWindow + " " + sc.InputTranscription.Text)
				if len(inputWindow) > 200 {
					inputWindow = inputWindow[len(inputWindow)-200:]
				}
				if cat := DetectCrisisCategory(inputWindow); cat != "" && !crisisSent[cat] {
					crisisSent[cat] = true
					sendJSON(map[string]any{"type": "crisis_alert", "category": cat})
				}
			}
			// Hanya OutputTranscription (suara AI) yang diteruskan ke frontend sebagai subtitle
			if sc.OutputTranscription != nil && sc.OutputTranscription.Text != "" {
				chunk := sc.OutputTranscription.Text
				aiTextLock.Lock()
				aiTextBuf.WriteString(chunk)
				aiTextBuf.WriteByte(' ')
				aiTextLock.Unlock()
				sendJSON(map[string]any{"type": "ai_subtitle", "text": chunk})
			}
			if sc.ModelTurn != nil {
				for _, part := range sc.ModelTurn.Parts {
					if part.InlineData != nil && len(part.InlineData.Data) > 0 {
						sendBinary(part.InlineData.Data)
					}
				}
			}
		}
	}

	if warnTimer != nil {
		warnTimer.Stop()
	}
	stopQuotaTicker()
	// Pastikan kuota final sudah tersimpan di store SEBELUM WebSocket ditutup ke frontend
	flushQuota(true)
	cancel()
	closeOut()
	<-writeDone
	saveSummary()
}

func (h *Handler) summarizeAndSave(ctx context.Context, userID, topic, aiTranscript string) {
	prompt := fmt.Sprintf(
		"Ringkas inti curhatan dan dukungan yang dibahas dari transkrip asisten berikut dalam maksimal 2 kalimat pendek bahasa Indonesia (tanpa judul, tanpa bullet, hangat & netral) untuk pengingat sesi berikutnya:\n\n%s",
		aiTranscript,
	)
	res, err := h.ai.Models.GenerateContent(ctx, h.cfg.GeminiSummaryModel, genai.Text(prompt), nil)
	summary := ""
	if err == nil && res != nil {
		summary = strings.TrimSpace(res.Text())
	}
	if summary == "" {
		runes := []rune(aiTranscript)
		if len(runes) > 180 {
			summary = string(runes[:180]) + "..."
		} else {
			summary = aiTranscript
		}
	}
	_ = h.store.SaveSummary(ctx, userID, MemorySummary{
		Summary:   summary,
		LastTopic: topic,
	})
}

func topicDisplayLabel(topicID string) string {
	switch topicID {
	case "relasi":
		return "LDR & Hubungan"
	case "keluarga":
		return "Rumah & Ortu"
	case "introvert":
		return "Sepi & Lelah"
	case "overthinking":
		return "Overthinking"
	case "hampa":
		return "Lagi Capek Aja"
	default:
		return "Curhat Bebas"
	}
}

func (h *Handler) saveCurhatHistoryRecord(userID, userName, topicID, sessionID string, startedAt time.Time, elapsedSec int) {
	if h == nil || h.pgPool == nil || strings.TrimSpace(userID) == "" || elapsedSec <= 0 {
		return
	}
	hostName := strings.TrimSpace(userName)
	if hostName == "" {
		hostName = "Kamu"
	}
	if len([]rune(hostName)) > 32 {
		hostName = string([]rune(hostName)[:32])
	}
	topicLabel := topicDisplayLabel(topicID)
	mm := elapsedSec / 60
	ss := elapsedSec % 60
	durationLabel := fmt.Sprintf("%02d:%02d", mm, ss)
	wibTime := startedAt.In(wibZone)
	months := []string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}
	dateLabel := fmt.Sprintf("%d %s %d", wibTime.Day(), months[wibTime.Month()-1], wibTime.Year())
	recordID := fmt.Sprintf("%s:%s", sessionID, userID)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	const q = `
INSERT INTO game_sessions (
    id, user_id, room_code, game_id, game_title, host_name, partner_name,
    date_label, headline_metric, metric_label, sub_metric, highlight_moment, points_earned
) VALUES ($1,$2,'CURHT','curhat-ai','Ruang Curhat AI',$3,'Teman Suara AI',$4,$5,'Durasi Curhat',$6,$7,0)
ON CONFLICT (id) DO NOTHING;
`
	if _, err := h.pgPool.Exec(
		ctx,
		q,
		recordID,
		userID,
		hostName,
		dateLabel,
		durationLabel,
		"Topik: "+topicLabel,
		fmt.Sprintf("Sesi curhat topik %s berlangsung selama %s.", topicLabel, durationLabel),
	); err != nil {
		log.Printf("[curhat] gagal simpan riwayat sesi ke postgres user=%s: %v", userID, err)
	}
}
