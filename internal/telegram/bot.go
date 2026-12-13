package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultAPIBaseURL = "https://api.telegram.org"

// ErrBotCannotReachUser menandakan user belum menekan /start di bot atau memblokir bot.
var ErrBotCannotReachUser = errors.New("bot tidak dapat mengirim pesan ke user")

type apiError struct {
	Method      string
	StatusCode  int
	Description string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("telegram api %s status %d: %s", e.Method, e.StatusCode, e.Description)
}

// BotUserRecorder menyimpan data akun & chat_id Telegram setiap kali user menekan /start di bot.
type BotUserRecorder interface {
	UpsertBotUser(ctx context.Context, telegramID int64, chatID int64, username string, firstName string) error
}

// RoomChecker memverifikasi apakah kode room 5 huruf masih aktif sebelum menampilkan tombol gabung.
type RoomChecker interface {
	RoomExists(ctx context.Context, code string) bool
}

// GameCatalogEntry merepresentasikan ringkasan game aktif untuk ditampilkan di bot Telegram.
type GameCatalogEntry struct {
	ID           string
	Title        string
	Subtitle     string
	CategoryType string
}

// GamesCatalogReader membaca daftar game aktif secara dinamis dari database.
type GamesCatalogReader interface {
	ActiveGamesForBot(ctx context.Context) ([]GameCatalogEntry, error)
}

type Bot struct {
	token              string
	webhookSecret      string
	miniAppURL         string
	apiBaseURL         string
	httpClient         *http.Client
	pollClient         *http.Client
	userRecorder       BotUserRecorder
	roomChecker        RoomChecker
	gamesCatalogReader GamesCatalogReader
}

func NewBot(token, webhookSecret, miniAppURL string) *Bot {
	cleanedURL := strings.TrimRight(strings.TrimSpace(miniAppURL), "/")
	if cleanedURL != "" && !strings.HasPrefix(strings.ToLower(cleanedURL), "https://") {
		log.Printf("[telegram-bot] WARN: MINI_APP_URL=%q bukan https:// — tombol WebApp dinonaktifkan sementara agar /start tidak ditolak Telegram (HTTP 400)", cleanedURL)
		cleanedURL = ""
	}

	return &Bot{
		token:         strings.TrimSpace(token),
		webhookSecret: strings.TrimSpace(webhookSecret),
		miniAppURL:    cleanedURL,
		apiBaseURL:    defaultAPIBaseURL,
		httpClient:    &http.Client{Timeout: 10 * time.Second},
		pollClient:    &http.Client{Timeout: 35 * time.Second},
	}
}

func (b *Bot) SetUserRecorder(recorder BotUserRecorder) {
	if b != nil {
		b.userRecorder = recorder
	}
}

func (b *Bot) SetRoomChecker(checker RoomChecker) {
	if b != nil {
		b.roomChecker = checker
	}
}

func (b *Bot) SetGamesCatalogReader(reader GamesCatalogReader) {
	if b != nil {
		b.gamesCatalogReader = reader
	}
}

func defaultBotGamesFallback() []GameCatalogEntry {
	return []GameCatalogEntry{
		{ID: "know-me", Title: "How Well Do You Know Me", Subtitle: "Tebak jawaban pasangan secara bersamaan (5 ronde).", CategoryType: "couple"},
		{ID: "honest-cards", Title: "Honest Cards", Subtitle: "Kartu deep talk fisik, swipe/tap untuk oper giliran.", CategoryType: "couple"},
		{ID: "truth-or-dare", Title: "Truth or Dare", Subtitle: "Jujur atau tantangan manis, boleh skip tanpa hukuman.", CategoryType: "couple"},
		{ID: "color-match", Title: "Color Match", Subtitle: "Ingat warna 3 detik lalu racik ulang pakai 3 slider HSL.", CategoryType: "couple"},
		{ID: "love-match", Title: "Love Match", Subtitle: "Pilih Ini atau Itu serentak untuk cek chemistry.", CategoryType: "couple"},
		{ID: "iq-duel", Title: "IQ Duel", Subtitle: "Adu logika, pola angka, dan trivia singkat.", CategoryType: "logic"},
		{ID: "escape-room", Title: "Escape Room", Subtitle: "Misi co-op 4 pintu dengan petunjuk berbeda di tiap layar!", CategoryType: "logic"},
		{ID: "asahotak", Title: "Asah Otak", Subtitle: "Teka-teki logika dan pengetahuan ringan.", CategoryType: "quiz"},
		{ID: "caklontong", Title: "Tebakan Cak Lontong", Subtitle: "Pertanyaan jebakan khas Cak Lontong.", CategoryType: "quiz"},
		{ID: "family100", Title: "Family 100", Subtitle: "Tebak semua jawaban survei populer!", CategoryType: "quiz"},
		{ID: "siapakahaku", Title: "Siapakah Aku?", Subtitle: "Tebak sosok atau benda dari petunjuk singkat.", CategoryType: "quiz"},
		{ID: "susunkata", Title: "Susun Kata", Subtitle: "Rangkai huruf acak menjadi kata yang tepat.", CategoryType: "logic"},
		{ID: "tebakbendera", Title: "Tebak Bendera", Subtitle: "Kenali bendera negara di seluruh dunia.", CategoryType: "visual"},
		{ID: "tebakbendera2", Title: "Tebak Bendera HD", Subtitle: "Edisi bendera resolusi tinggi.", CategoryType: "visual"},
		{ID: "tebakgambar", Title: "Tebak Gambar", Subtitle: "Tebak frasa unik dari rangkaian gambar.", CategoryType: "visual"},
		{ID: "tebakkabupaten", Title: "Tebak Kabupaten", Subtitle: "Tebak nama kabupaten dari lambang daerahnya.", CategoryType: "visual"},
		{ID: "tebakkalimat", Title: "Tebak Kalimat", Subtitle: "Lengkapi kalimat rumpang yang tepat.", CategoryType: "quiz"},
		{ID: "tebakkata", Title: "Tebak Kata", Subtitle: "Tebak satu kata rahasia dari petunjuk terkait.", CategoryType: "quiz"},
		{ID: "tebakkimia", Title: "Tebak Unsur Kimia", Subtitle: "Tebak lambang unsur kimia dari namanya.", CategoryType: "logic"},
		{ID: "tebaklagu", Title: "Tebak Lagu", Subtitle: "Dengarkan cuplikan audio dan tebak judulnya.", CategoryType: "visual"},
		{ID: "tebaklirik", Title: "Tebak Lirik", Subtitle: "Lanjutkan potongan lirik lagu populer.", CategoryType: "quiz"},
		{ID: "tebaktebakan", Title: "Tebak-Tebakan", Subtitle: "Tebak-tebakan receh & seru.", CategoryType: "quiz"},
		{ID: "tekateki", Title: "Teka-Teki", Subtitle: "Pecahkan teka-teki klasik bersama pasangan.", CategoryType: "quiz"},
	}
}

func (b *Bot) activeGamesList(ctx context.Context) []GameCatalogEntry {
	if b != nil && b.gamesCatalogReader != nil {
		if games, err := b.gamesCatalogReader.ActiveGamesForBot(ctx); err == nil && len(games) > 0 {
			return games
		}
	}
	return defaultBotGamesFallback()
}

func (b *Bot) endpoint(method string) string {
	base := strings.TrimRight(b.apiBaseURL, "/")
	if base == "" {
		base = defaultAPIBaseURL
	}
	return fmt.Sprintf("%s/bot%s/%s", base, b.token, method)
}

func (b *Bot) Enabled() bool {
	return b != nil && b.token != ""
}

// ==========================================================
// TELEGRAM UPDATE PAYLOAD MODELS
// ==========================================================

type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

type Message struct {
	MessageID int64   `json:"message_id"`
	From      *TGUser `json:"from"`
	Chat      TGChat  `json:"chat"`
	Text      string  `json:"text"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    TGUser   `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type TGUser struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

type TGChat struct {
	ID int64 `json:"id"`
}

const (
	btnStylePrimary = "primary"
	btnStyleSuccess = "success"
	btnStyleDanger  = "danger"
)

type inlineKeyboardMarkup struct {
	InlineKeyboard [][]inlineKeyboardButton `json:"inline_keyboard"`
}

type inlineKeyboardButton struct {
	Text         string      `json:"text"`
	CallbackData string      `json:"callback_data,omitempty"`
	WebApp       *webAppInfo `json:"web_app,omitempty"`
	Style        string      `json:"style,omitempty"`
}

type webAppInfo struct {
	URL string `json:"url"`
}

// RegisterCommands mendaftarkan menu slash command (/start, /help, /games) saat startup.
func (b *Bot) RegisterCommands(ctx context.Context) error {
	if !b.Enabled() {
		return nil
	}
	gamesCount := len(b.activeGamesList(ctx))
	payload := map[string]any{
		"commands": []map[string]string{
			{"command": "start", "description": "Mulai & buat room berdua di Duaan"},
			{"command": "help", "description": "Panduan cara main & fitur Duaan"},
			{"command": "games", "description": fmt.Sprintf("Lihat daftar %d game berdua", gamesCount)},
		},
	}
	return b.callAPI(ctx, "setMyCommands", payload)
}

// SetWebhook mendaftarkan URL webhook HTTPS otomatis (misal saat deploy di Render).
func (b *Bot) SetWebhook(ctx context.Context, webhookURL string) error {
	if !b.Enabled() {
		return nil
	}
	u := strings.TrimSpace(webhookURL)
	if !strings.HasPrefix(strings.ToLower(u), "https://") {
		return fmt.Errorf("webhook URL wajib https://, dapat: %q", u)
	}
	payload := map[string]any{
		"url":             u,
		"allowed_updates": []string{"message", "callback_query"},
	}
	if b.webhookSecret != "" {
		payload["secret_token"] = b.webhookSecret
	}
	if err := b.callAPI(ctx, "setWebhook", payload); err != nil {
		return err
	}
	log.Printf("[telegram-bot] setWebhook berhasil -> %s", u)
	return nil
}

// deleteWebhook menghapus webhook aktif agar long-polling getUpdates tidak terkena HTTP 409 Conflict.
func (b *Bot) deleteWebhook(ctx context.Context) error {
	delCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return b.callAPI(delCtx, "deleteWebhook", map[string]any{"drop_pending_updates": false})
}

// StartPolling menjalankan mode long-polling (untuk dev lokal tanpa HTTPS tunnel/ngrok).
func (b *Bot) StartPolling(ctx context.Context) {
	if !b.Enabled() {
		return
	}
	if err := b.deleteWebhook(ctx); err != nil {
		log.Printf("[telegram-bot] deleteWebhook gagal saat startup: %v", err)
	}

	log.Printf("[telegram-bot] Mode long-polling lokal aktif (menunggu /start, /help, /games)...")
	var offset int64 = 0

	for {
		select {
		case <-ctx.Done():
			log.Printf("[telegram-bot] Polling dihentikan.")
			return
		default:
		}

		updates, err := b.getUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("[telegram-bot] getUpdates error: %v", err)
			var tgErr *apiError
			if errors.As(err, &tgErr) && tgErr.StatusCode == http.StatusConflict {
				if delErr := b.deleteWebhook(ctx); delErr != nil {
					log.Printf("[telegram-bot] retry deleteWebhook gagal: %v", delErr)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			continue
		}

		for _, upd := range updates {
			if upd.UpdateID >= offset {
				offset = upd.UpdateID + 1
			}
			go b.processUpdate(upd)
		}
	}
}

func (b *Bot) getUpdates(ctx context.Context, offset int64) ([]Update, error) {
	payload := map[string]any{
		"offset":          offset,
		"timeout":         25,
		"allowed_updates": []string{"message", "callback_query"},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint("getUpdates"), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := b.pollClient.Do(req)
	if err != nil {
		return nil, b.sanitizeErr(err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, b.sanitizeErr(err)
	}

	var result struct {
		OK          bool     `json:"ok"`
		Description string   `json:"description"`
		Result      []Update `json:"result"`
	}
	if err := json.Unmarshal(bodyBytes, &result); err != nil {
		snippet := strings.TrimSpace(string(bodyBytes))
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		return nil, fmt.Errorf("getUpdates HTTP %d (non-JSON): %s", resp.StatusCode, snippet)
	}
	if resp.StatusCode >= 400 || !result.OK {
		desc := result.Description
		if desc == "" {
			desc = strings.TrimSpace(string(bodyBytes))
		}
		return nil, &apiError{
			Method:      "getUpdates",
			StatusCode:  resp.StatusCode,
			Description: desc,
		}
	}
	return result.Result, nil
}

// HandleWebhook memproses POST webhook dari Telegram Bot API.
func (b *Bot) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !b.Enabled() {
		log.Printf("[telegram-bot] webhook 503: TELEGRAM_BOT_TOKEN kosong")
		http.Error(w, "telegram bot disabled", http.StatusServiceUnavailable)
		return
	}
	if b.webhookSecret != "" {
		got := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
		if got != b.webhookSecret {
			log.Printf("[telegram-bot] webhook 403: X-Telegram-Bot-Api-Secret-Token tidak cocok (pastikan secret_token saat setWebhook sama dengan TELEGRAM_WEBHOOK_SECRET)")
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	}

	var upd Update
	if err := json.NewDecoder(io.LimitReader(r.Body, 128*1024)).Decode(&upd); err != nil {
		log.Printf("[telegram-bot] webhook 400: gagal decode payload: %v", err)
		http.Error(w, "invalid update payload", http.StatusBadRequest)
		return
	}

	// Jawab 200 OK cepat ke Telegram, proses balasan secara async agar tidak timeout
	w.WriteHeader(http.StatusOK)
	go b.processUpdate(upd)
}

func (b *Bot) processUpdate(upd Update) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if upd.Message != nil && upd.Message.Text != "" {
		log.Printf("[telegram-bot] update #%d chat=%d text=%q", upd.UpdateID, upd.Message.Chat.ID, upd.Message.Text)
		b.handleMessage(ctx, upd.Message)
		return
	}
	if upd.CallbackQuery != nil {
		log.Printf("[telegram-bot] callback #%d data=%q", upd.UpdateID, upd.CallbackQuery.Data)
		b.handleCallback(ctx, upd.CallbackQuery)
	}
}

func (b *Bot) handleMessage(ctx context.Context, msg *Message) {
	text := strings.TrimSpace(msg.Text)
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return
	}

	cmd := strings.ToLower(fields[0])
	// Hapus suffix @NamaBot jika dipanggil lewat grup/autocomplete
	if idx := strings.Index(cmd, "@"); idx != -1 {
		cmd = cmd[:idx]
	}

	firstName := "kamu"
	if msg.From != nil && strings.TrimSpace(msg.From.FirstName) != "" {
		firstName = strings.TrimSpace(msg.From.FirstName)
	}

	var err error
	switch cmd {
	case "/start":
		if b.userRecorder != nil && msg.From != nil && msg.From.ID != 0 {
			if recErr := b.userRecorder.UpsertBotUser(
				ctx,
				msg.From.ID,
				msg.Chat.ID,
				msg.From.Username,
				msg.From.FirstName,
			); recErr != nil {
				log.Printf("[telegram-bot] gagal mencatat user /start tg:%d: %v", msg.From.ID, recErr)
			}
		}

		roomCode := ""
		if len(fields) > 1 {
			argUpper := strings.ToUpper(fields[1])
			candidate := strings.TrimPrefix(strings.TrimPrefix(argUpper, "ROOM_"), "VOICE_")
			if len(candidate) == 5 {
				roomCode = candidate
			}
		}
		if roomCode != "" && b.roomChecker != nil && !b.roomChecker.RoomExists(ctx, roomCode) {
			replyText, kb := b.buildRoomNotFoundView(ctx, firstName, roomCode)
			err = b.sendMessage(ctx, msg.Chat.ID, replyText, kb)
		} else {
			replyText, kb := b.buildWelcomeView(ctx, firstName, roomCode)
			err = b.sendMessage(ctx, msg.Chat.ID, replyText, kb)
		}

	case "/help":
		replyText, kb := b.buildHelpMenuView(ctx)
		err = b.sendMessage(ctx, msg.Chat.ID, replyText, kb)

	case "/games":
		replyText, kb := b.buildGamesView(ctx)
		err = b.sendMessage(ctx, msg.Chat.ID, replyText, kb)

	default:
		replyText := "<b>💬 DUAAN Bot</b>\n" +
			"<u>Perintah yang Tersedia</u>\n\n" +
			"<blockquote>Ketik /start untuk membuka <b>Duaan</b>, /games untuk lihat daftar game, atau /help untuk panduan lengkap.</blockquote>"
		err = b.sendMessage(ctx, msg.Chat.ID, replyText, b.buildCompactLaunchKeyboard(ctx, ""))
	}

	if err != nil {
		log.Printf("[telegram-bot] gagal membalas %s ke chat=%d: %v", cmd, msg.Chat.ID, err)
	}
}

func (b *Bot) handleCallback(ctx context.Context, cq *CallbackQuery) {
	// Matikan spinner loading di tombol Telegram secepat mungkin
	_ = b.callAPI(ctx, "answerCallbackQuery", map[string]any{
		"callback_query_id": cq.ID,
	})

	if cq.Message == nil {
		return
	}

	var text string
	var kb *inlineKeyboardMarkup

	switch cq.Data {
	case "help:close":
		if err := b.deleteMessage(ctx, cq.Message.Chat.ID, cq.Message.MessageID); err != nil {
			log.Printf("[telegram-bot] gagal deleteMessage callback=%s: %v", cq.Data, err)
		}
		return
	case "help:howto":
		text, kb = b.buildHowToView()
	case "help:games":
		text, kb = b.buildGamesView(ctx)
	case "help:curhat":
		text, kb = b.buildCurhatView()
	case "help:tips":
		text, kb = b.buildTipsView()
	default:
		text, kb = b.buildHelpMenuView(ctx)
	}

	if err := b.editMessage(ctx, cq.Message.Chat.ID, cq.Message.MessageID, text, kb); err != nil {
		// Abaikan error wajar jika user klik tombol yang sama 2x
		if !strings.Contains(strings.ToLower(err.Error()), "message is not modified") {
			log.Printf("[telegram-bot] gagal editMessage callback=%s: %v", cq.Data, err)
		}
	}
}

// ==========================================================
// VIEW TEMPLATES & INLINE KEYBOARDS
// ==========================================================

func (b *Bot) launchURL(roomCode string) string {
	if b.miniAppURL == "" || !strings.HasPrefix(strings.ToLower(b.miniAppURL), "https://") {
		return ""
	}
	if roomCode != "" {
		return fmt.Sprintf("%s?room=%s", b.miniAppURL, roomCode)
	}
	return b.miniAppURL
}

func (b *Bot) buildCompactLaunchKeyboard(ctx context.Context, roomCode string) *inlineKeyboardMarkup {
	gamesCount := len(b.activeGamesList(ctx))
	rows := [][]inlineKeyboardButton{}
	if u := b.launchURL(roomCode); u != "" {
		label := "🚀 Main Duaan Sekarang"
		if roomCode != "" {
			label = fmt.Sprintf("🚪 Gabung Room %s", roomCode)
		}
		rows = append(rows, []inlineKeyboardButton{
			{Text: label, WebApp: &webAppInfo{URL: u}, Style: btnStylePrimary},
		})
	}
	rows = append(rows, []inlineKeyboardButton{
		{Text: "📖 Cara Main", CallbackData: "help:howto", Style: btnStyleSuccess},
		{Text: fmt.Sprintf("🎮 Daftar %d Game", gamesCount), CallbackData: "help:games", Style: btnStylePrimary},
	})
	rows = append(rows, []inlineKeyboardButton{
		{Text: "🎙️ Ruang Curhat AI", CallbackData: "help:curhat", Style: btnStyleSuccess},
	})
	rows = append(rows, []inlineKeyboardButton{
		{Text: "✕ Tutup", CallbackData: "help:close", Style: btnStyleDanger},
	})
	return &inlineKeyboardMarkup{InlineKeyboard: rows}
}

func (b *Bot) buildWelcomeView(ctx context.Context, firstName, roomCode string) (string, *inlineKeyboardMarkup) {
	if roomCode != "" {
		text := fmt.Sprintf(
			"<b>💌 DUAAN • Undangan Room</b>\n"+
				"<u>Status: Menunggu Kamu Bergabung</u>\n\n"+
				"<blockquote>Hai <b>%s</b>!\n"+
				"Kamu mendapat undangan masuk ke Room <code>%s</code>.</blockquote>\n\n"+
				"Tekan tombol biru di bawah untuk langsung gabung bareng pasanganmu.",
			escapeHTML(firstName),
			escapeHTML(roomCode),
		)
		return text, b.buildCompactLaunchKeyboard(ctx, roomCode)
	}

	gamesCount := len(b.activeGamesList(ctx))
	text := fmt.Sprintf(
		"<b>✨ DUAAN • Ruang Kencan Virtual</b>\n"+
			"<u>Status: Siap Dimainkan</u>\n\n"+
			"<blockquote>Hai <b>%s</b>!\n"+
			"Main bareng pasangan jarak jauh tanpa registrasi ribet.</blockquote>\n\n"+
			"• <b>%d Game Interaktif:</b> kuis, tebak gambar/lagu, family 100, deep talk, adu warna, hingga escape room\n"+
			"• <b>Metode Buat Room Berdua:</b> buat 1 room berdua kode 5 huruf, lalu pilih atau ganti game kapan saja di Lobby\n"+
			"• <b>Ruang Curhat AI (Solo):</b> panggilan suara privat dengan AI saat butuh teman cerita sendiri\n"+
			"• <b>Sinkron Real-time:</b> streak otomatis tersimpan ke akun Telegram-mu\n\n"+
			"<i>Pilih tombol di bawah untuk mulai atau lihat panduan:</i>",
		escapeHTML(firstName),
		gamesCount,
	)
	return text, b.buildCompactLaunchKeyboard(ctx, "")
}

func (b *Bot) buildRoomNotFoundView(ctx context.Context, firstName, roomCode string) (string, *inlineKeyboardMarkup) {
	text := fmt.Sprintf(
		"<b>⚠️ DUAAN • Room Tidak Ditemukan</b>\n"+
			"<u>Kode: <code>%s</code></u>\n\n"+
			"<blockquote>Hai <b>%s</b>, room <code>%s</code> sudah berakhir atau belum dibuat oleh Host.</blockquote>\n\n"+
			"Minta pasanganmu buat room baru, atau tekan tombol di bawah untuk langsung buka Duaan.",
		escapeHTML(roomCode),
		escapeHTML(firstName),
		escapeHTML(roomCode),
	)
	return text, b.buildCompactLaunchKeyboard(ctx, "")
}

func (b *Bot) buildHelpMenuView(ctx context.Context) (string, *inlineKeyboardMarkup) {
	gamesCount := len(b.activeGamesList(ctx))
	text := "<b>📘 DUAAN • Pusat Bantuan</b>\n" +
		"<u>Panduan Cepat &amp; Daftar Fitur</u>\n\n" +
		"<blockquote>Pilih topik bantuan melalui tombol berwarna di bawah, atau tekan <b>Buka Duaan</b> untuk langsung masuk ke aplikasi.</blockquote>"
	rows := [][]inlineKeyboardButton{
		{
			{Text: "📖 Cara Main (3 Langkah)", CallbackData: "help:howto", Style: btnStyleSuccess},
			{Text: fmt.Sprintf("🎮 Daftar %d Game", gamesCount), CallbackData: "help:games", Style: btnStylePrimary},
		},
		{
			{Text: "🎙️ Ruang Curhat AI", CallbackData: "help:curhat", Style: btnStylePrimary},
			{Text: "💡 Tips & Fitur Room", CallbackData: "help:tips", Style: btnStyleSuccess},
		},
	}
	if u := b.launchURL(""); u != "" {
		rows = append(rows, []inlineKeyboardButton{
			{Text: "🚀 Buka Duaan", WebApp: &webAppInfo{URL: u}, Style: btnStylePrimary},
		})
	}
	rows = append(rows, []inlineKeyboardButton{
		{Text: "✕ Tutup", CallbackData: "help:close", Style: btnStyleDanger},
	})
	return text, &inlineKeyboardMarkup{InlineKeyboard: rows}
}

func (b *Bot) buildHowToView() (string, *inlineKeyboardMarkup) {
	text := "<b>📖 Cara Main Duaan</b>\n" +
		"<u>Metode Buat Room Berdua (&lt; 15 Detik)</u>\n\n" +
		"<blockquote><b>1.</b> Tekan <b>Buka Duaan</b> lalu isi nama panggilan &amp; warna avatar.\n" +
		"<b>2.</b> Pilih <b>Buat Room Berdua</b> untuk dapat kode 5 huruf, lalu klik <b>Bagikan Telegram</b> ke pasanganmu (atau masukkan kode room).\n" +
		"<b>3.</b> Setelah berdua masuk Lobby, pilih atau ganti game kapan saja dari katalog, atur jumlah soal/mode, lalu tekan <b>Mulai Main Sekarang</b>!</blockquote>\n\n" +
		"<i>Ingin main sendiri dulu? Di Lobby tersedia mode Partner Bot dan Mode 1 HP Bergantian.</i>"
	return text, b.buildSubMenuKeyboard()
}

func (b *Bot) buildGamesView(ctx context.Context) (string, *inlineKeyboardMarkup) {
	games := b.activeGamesList(ctx)
	var listBuilder strings.Builder
	for i, g := range games {
		if i > 0 {
			listBuilder.WriteString("\n")
		}
		sub := strings.TrimSpace(g.Subtitle)
		if sub != "" {
			listBuilder.WriteString(fmt.Sprintf("<b>%d. %s</b> — %s", i+1, escapeHTML(g.Title), escapeHTML(sub)))
		} else {
			listBuilder.WriteString(fmt.Sprintf("<b>%d. %s</b>", i+1, escapeHTML(g.Title)))
		}
	}

	text := fmt.Sprintf(
		"<b>🎮 DUAAN • %d Game Berdua</b>\n"+
			"<u>Buat Room Berdua • Partner Bot • 1 HP Bergantian</u>\n\n"+
			"<blockquote expandable>%s</blockquote>\n\n"+
			"<i>Ketuk kotak di atas untuk melihat seluruh daftar game, atau langsung mulai main.</i>",
		len(games),
		listBuilder.String(),
	)
	return text, b.buildSubMenuKeyboard()
}

func (b *Bot) buildCurhatView() (string, *inlineKeyboardMarkup) {
	text := "<b>🎙️ DUAAN • Ruang Curhat AI</b>\n" +
		"<u>Ngobrol Suara Privat (Bukan Game Berdua)</u>\n\n" +
		"<blockquote>Fitur ini <b>terpisah dari game berdua</b> — khusus untuk sesi solo &amp; privat lewat tab <b>Curhat</b> di aplikasi (tanpa kode room dan tanpa pasangan).</blockquote>\n\n" +
		"<blockquote expandable>• <b>Voice Call Real-Time:</b> Ngobrol langsung lewat panggilan suara 2 arah dengan AI yang empatik dan responsif.\n" +
		"• <b>Pilihan Topik / Suasana Hati:</b> Pilih topik seperti <i>LDR &amp; Hubungan</i>, <i>Rumah &amp; Ortu</i>, <i>Sepi &amp; Lelah</i>, <i>Overthinking</i>, <i>Lagi Capek Aja</i>, atau <i>Curhat Bebas</i>.\n" +
		"• <b>Kontrol &amp; Privasi:</b> Dilengkapi tombol <b>Mute</b>, toggle <b>Subtitle AI</b>, serta <b>Reset Ingatan</b> kapan saja agar obrolan tetap privat.\n" +
		"• <b>Kuota Harian:</b> Setiap sesi memiliki batas durasi dan kuota harian yang bisa dipantau langsung di tab Curhat.</blockquote>\n\n" +
		"<i>Tekan <b>Buka Duaan</b> lalu pilih tab <b>Curhat</b> di bagian bawah untuk mulai.</i>"
	return text, b.buildSubMenuKeyboard()
}

func (b *Bot) buildTipsView() (string, *inlineKeyboardMarkup) {
	text := "<b>💡 Tips &amp; Fitur di Dalam Room</b>\n" +
		"<u>Biar Momen Main Makin Seru</u>\n\n" +
		"<blockquote expandable>• <b>Grace Period 5 Menit:</b> Kalau salah satu pindah chat sebentar, room tidak langsung mati.\n" +
		"• <b>Quick Reaction &amp; Colek:</b> Kirim emoji melayang atau getaran halus kalau pasanganmu lagi melamun.\n" +
		"• <b>Night Date Mode:</b> Tekan ikon bulan di pojok kanan atas untuk mode gelap ramah mata sebelum tidur.\n" +
		"• <b>Date Recap 9:16:</b> Selesai main, simpan poster ringkasan PNG buat Story &amp; perpanjang Streak Harian!</blockquote>"
	return text, b.buildSubMenuKeyboard()
}

func (b *Bot) buildSubMenuKeyboard() *inlineKeyboardMarkup {
	rows := [][]inlineKeyboardButton{
		{
			{Text: "← Kembali ke Menu", CallbackData: "help:menu", Style: btnStyleSuccess},
			{Text: "✕ Tutup", CallbackData: "help:close", Style: btnStyleDanger},
		},
	}
	if u := b.launchURL(""); u != "" {
		rows = append(rows, []inlineKeyboardButton{
			{Text: "🚀 Buka Duaan", WebApp: &webAppInfo{URL: u}, Style: btnStylePrimary},
		})
	}
	return &inlineKeyboardMarkup{InlineKeyboard: rows}
}

// ==========================================================
// BOT API HTTP HELPERS
// ==========================================================

func (b *Bot) sendMessage(ctx context.Context, chatID int64, text string, kb *inlineKeyboardMarkup) error {
	payload := map[string]any{
		"chat_id":    chatID,
		"text":       text,
		"parse_mode": "HTML",
	}
	if kb != nil {
		payload["reply_markup"] = kb
	}
	return b.callAPI(ctx, "sendMessage", payload)
}

func (b *Bot) editMessage(ctx context.Context, chatID, messageID int64, text string, kb *inlineKeyboardMarkup) error {
	payload := map[string]any{
		"chat_id":    chatID,
		"message_id": messageID,
		"text":       text,
		"parse_mode": "HTML",
	}
	if kb != nil {
		payload["reply_markup"] = kb
	}
	return b.callAPI(ctx, "editMessageText", payload)
}

func (b *Bot) deleteMessage(ctx context.Context, chatID, messageID int64) error {
	return b.callAPI(ctx, "deleteMessage", map[string]any{
		"chat_id":    chatID,
		"message_id": messageID,
	})
}

// SendPhoto mengirim gambar PNG via multipart/form-data ke chat Telegram user.
func (b *Bot) SendPhoto(ctx context.Context, chatID int64, filename string, photoBytes []byte, caption string) error {
	if !b.Enabled() {
		return errors.New("telegram bot disabled")
	}
	if chatID == 0 {
		return errors.New("chat_id tidak valid")
	}
	if len(photoBytes) == 0 {
		return errors.New("file foto kosong")
	}
	if strings.TrimSpace(filename) == "" {
		filename = "duaan-recap.png"
	}

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)

	if err := writer.WriteField("chat_id", strconv.FormatInt(chatID, 10)); err != nil {
		return err
	}
	if strings.TrimSpace(caption) != "" {
		if err := writer.WriteField("parse_mode", "HTML"); err != nil {
			return err
		}
		if err := writer.WriteField("caption", caption); err != nil {
			return err
		}
	}

	partHeader := make(textproto.MIMEHeader)
	safeFile := strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(filename)
	partHeader.Set("Content-Disposition", fmt.Sprintf(`form-data; name="photo"; filename="%s"`, safeFile))
	partHeader.Set("Content-Type", "image/png")
	part, err := writer.CreatePart(partHeader)
	if err != nil {
		return err
	}
	if _, err := part.Write(photoBytes); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint("sendPhoto"), &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := b.httpClient.Do(req)
	if err != nil {
		err = b.sanitizeErr(err)
		log.Printf("[telegram-bot] call sendPhoto error: %v", err)
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return b.sanitizeErr(err)
	}

	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(respBytes, &parsed)

	if resp.StatusCode >= 400 || (len(respBytes) > 0 && !parsed.OK && parsed.Description != "") {
		desc := parsed.Description
		if desc == "" {
			desc = strings.TrimSpace(string(respBytes))
		}
		lowerDesc := strings.ToLower(desc)
		log.Printf("[telegram-bot] sendPhoto HTTP %d: %s", resp.StatusCode, desc)
		if resp.StatusCode == http.StatusForbidden ||
			(resp.StatusCode == http.StatusBadRequest &&
				(strings.Contains(lowerDesc, "chat not found") ||
					strings.Contains(lowerDesc, "initiate conversation") ||
					strings.Contains(lowerDesc, "blocked"))) {
			return fmt.Errorf("%w: %s", ErrBotCannotReachUser, desc)
		}
		return &apiError{
			Method:      "sendPhoto",
			StatusCode:  resp.StatusCode,
			Description: desc,
		}
	}
	return nil
}

func (b *Bot) callAPI(ctx context.Context, method string, body any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint(method), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := b.httpClient.Do(req)
	if err != nil {
		err = b.sanitizeErr(err)
		log.Printf("[telegram-bot] call %s error: %v", method, err)
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return b.sanitizeErr(err)
	}

	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(respBytes, &parsed)

	if resp.StatusCode >= 400 || (len(respBytes) > 0 && !parsed.OK && parsed.Description != "") {
		desc := parsed.Description
		if desc == "" {
			desc = strings.TrimSpace(string(respBytes))
		}
		log.Printf("[telegram-bot] %s HTTP %d: %s", method, resp.StatusCode, desc)
		return &apiError{
			Method:      method,
			StatusCode:  resp.StatusCode,
			Description: desc,
		}
	}
	return nil
}

func escapeHTML(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// sanitizeErr menyensor token bot dari pesan error (mis. *url.Error dari net/http)
// agar tidak bocor ke log server saat koneksi gagal atau timeout.
func (b *Bot) sanitizeErr(err error) error {
	if err == nil || b == nil || b.token == "" {
		return err
	}
	msg := err.Error()
	if !strings.Contains(msg, b.token) {
		return err
	}
	var uErr *url.Error
	if errors.As(err, &uErr) {
		return &url.Error{
			Op:  uErr.Op,
			URL: strings.ReplaceAll(uErr.URL, b.token, "[REDACTED]"),
			Err: b.sanitizeErr(uErr.Err),
		}
	}
	return &redactedError{
		msg: strings.ReplaceAll(msg, b.token, "[REDACTED]"),
		err: err,
	}
}
