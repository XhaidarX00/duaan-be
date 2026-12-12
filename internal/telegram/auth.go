package telegram

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxInitDataAge = 24 * time.Hour

type WebAppUser struct {
	ID           int64  `json:"id"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Username     string `json:"username"`
	LanguageCode string `json:"language_code"`
}

// VerifyInitData memverifikasi tanda tangan HMAC-SHA256 dari Telegram Mini App initData.
// Ref: https://core.telegram.org/bots/webapps#validating-data-received-via-the-mini-app
func VerifyInitData(initData string, botToken string) (*WebAppUser, error) {
	if strings.TrimSpace(botToken) == "" {
		return nil, errors.New("TELEGRAM_BOT_TOKEN belum dikonfigurasi")
	}
	if strings.TrimSpace(initData) == "" {
		return nil, errors.New("initData kosong")
	}

	values, err := url.ParseQuery(initData)
	if err != nil {
		return nil, fmt.Errorf("gagal parse initData: %w", err)
	}

	receivedHash := values.Get("hash")
	if receivedHash == "" {
		return nil, errors.New("hash tidak ditemukan di initData")
	}

	// Cek usia auth_date untuk mencegah replay attack
	if rawDate := values.Get("auth_date"); rawDate != "" {
		authUnix, err := strconv.ParseInt(rawDate, 10, 64)
		if err != nil {
			return nil, errors.New("auth_date tidak valid")
		}
		age := time.Since(time.Unix(authUnix, 0))
		if age > maxInitDataAge || age < -5*time.Minute {
			return nil, errors.New("initData sudah kedaluwarsa")
		}
	}

	// Susun data_check_string dari semua field selain hash, urut abjad
	keys := make([]string, 0, len(values))
	for k := range values {
		if k == "hash" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", k, values.Get(k)))
	}
	dataCheckString := strings.Join(parts, "\n")

	// secret_key = HMAC_SHA256("WebAppData", bot_token)
	secretMac := hmac.New(sha256.New, []byte("WebAppData"))
	secretMac.Write([]byte(botToken))
	secretKey := secretMac.Sum(nil)

	// expected_hash = HMAC_SHA256(secret_key, data_check_string)
	dataMac := hmac.New(sha256.New, secretKey)
	dataMac.Write([]byte(dataCheckString))
	expectedHex := hex.EncodeToString(dataMac.Sum(nil))

	if !hmac.Equal([]byte(strings.ToLower(expectedHex)), []byte(strings.ToLower(receivedHash))) {
		return nil, errors.New("signature initData tidak valid")
	}

	rawUser := values.Get("user")
	if rawUser == "" {
		return nil, errors.New("data user tidak ada di initData")
	}

	var user WebAppUser
	if err := json.Unmarshal([]byte(rawUser), &user); err != nil {
		return nil, fmt.Errorf("gagal decode JSON user: %w", err)
	}
	if user.ID == 0 {
		return nil, errors.New("telegram user id tidak valid")
	}

	return &user, nil
}
