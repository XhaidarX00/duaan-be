package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

func intPtr(v int) *int { return &v }

func CuratedQuestionsSeed() []QuestionRecord {
	var out []QuestionRecord

	// 1. KNOW ME
	knowMe := map[string][]struct {
		id      string
		q       string
		options []string
	}{
		"santai": {
			{"km-s1", "Kalau lagi capek banget pulang kerja/kuliah, pelarian paling ampuh tuh ngapain?", []string{"Tiduran sambil scroll HP", "Jajan makanan favorit", "Langsung tidur pulas", "Curhat panjang lebar"}},
			{"km-s2", "Kalau kita tiba-tiba punya cuti 3 hari gratis, destinasi impian pertamanya?", []string{"Staycation santai di villa", "Kulineran keliling kota", "Pantai lihat sunset", "Di rumah aja maraton film"}},
			{"km-s3", "Minuman wajib yang paling sering dipesan kalau lagi nongkrong?", []string{"Kopi susu gula aren", "Matcha atau teh susu", "Es teh tawar aja", "Jus buah / non-kopi segar"}},
			{"km-s4", "Kebiasaan kecil yang paling sering bikin telat siap-siap?", []string{"Bingung pilih baju", "Keasyikan main HP", "Mandi terlalu lama", "Cek barang bolak-balik"}},
			{"km-s5", "Kalau pesan makanan online tengah malam, menu yang paling menggoda?", []string{"Martabak manis/telur", "Mie goreng / mie kuah", "Ayam geprek pedas", "Camilan manis / dessert"}},
			{"km-s6", "Tipe tontonan yang paling betah ditonton bareng pas lagi teleponan?", []string{"Komedi ringan", "Thriller / misteri", "Romcom hangat", "Dokumenter atau YouTube"}},
		},
		"deep": {
			{"km-d1", "Saat lagi ada masalah berat, dukungan seperti apa yang paling dibutuhin?", []string{"Didengerin tanpa disela", "Dikasih solusi praktis", "Ditemenin diam di telepon", "Diajak ketawa biar lupa sebentar"}},
			{"km-d2", "Hal yang paling sering bikin overthinking tengah malam?", []string{"Masa depan & karier", "Takut mengecewakan orang dekat", "Kangen tapi terhalang jarak", "Hal-hal kecil yang belum selesai"}},
			{"km-d3", "Bentuk perhatian kecil yang diam-diam paling bikin luluh?", []string{"Diingetin makan & istirahat", "Dikirimin pesan panjang tak terduga", "Diingat detail kecil ceritaku", "Diajak telepon tanpa alasan"}},
			{"km-d4", "Kalau lagi beda pendapat, gaya penyelesaian yang paling nyaman?", []string{"Langsung bahas sampai tuntas", "Tenangin diri dulu baru ngobrol", "Kirim chat panjang biar jelas", "Teleponan biar dengar nada suara"}},
			{"km-d5", "Satu nilai hidup yang paling dipegang teguh selama ini?", []string{"Kejujuran di atas segalanya", "Kesetiaan & konsistensi", "Saling tumbuh bareng", "Ketenangan & rasa aman"}},
		},
		"romantis": {
			{"km-r1", "Hal pertama yang paling pengen dilakukan pas nanti akhirnya ketemu lagi?", []string{"Peluk lama banget", "Langsung cari makan berdua", "Jalan santai pegangan tangan", "Ngobrol tatap muka tanpa HP"}},
			{"km-r2", "Momen kencan virtual favorit yang paling bikin senyum-senyum sendiri?", []string{"Sleep call sampai ketiduran", "Nonton bareng sambil komentar", "Main game seru bareng", "Random update foto kegiatan"}},
			{"km-r3", "Bahasa cinta (love language) yang paling terasa kuat akhir-akhir ini?", []string{"Words of affirmation", "Quality time", "Physical touch", "Acts of service / hadiah kecil"}},
			{"km-r4", "Kapan biasanya rasa kangen muncul paling keras?", []string{"Pas mau tidur malam", "Pas lihat tempat/makanan enak", "Pas hari lagi berat banget", "Pas akhir pekan sepi"}},
			{"km-r5", "Hal manis apa dari pasangan yang paling gampang bikin salting?", []string{"Panggilan sayang tiba-tiba", "Pujian tulus yang mendadak", "Suara serak baru bangun tidur", "Tatapan mata pas video call"}},
		},
	}
	for mood, list := range knowMe {
		for _, item := range list {
			out = append(out, QuestionRecord{
				ID:           item.id,
				GameID:       "know-me",
				Mood:         mood,
				QuestionText: item.q,
				Options:      item.options,
				Source:       "curated",
			})
		}
	}

	// 2. HONEST CARDS
	honest := map[string][]string{
		"santai": {
			"Apa momen paling konyol kita yang sampai sekarang masih bikin kamu ketawa kalau diingat?",
			"Kalau kita buka usaha kecil bareng di masa depan, kamu pengen jualan apa dan siapa yang pegang kasir?",
			"Kebiasaan unikku apa yang awalnya bikin kamu heran, tapi sekarang malah kangen kalau nggak ada?",
			"Lagu apa yang setiap kali kamu dengar langsung bikin kamu keingat aku?",
			"Kalau besok kita tukeran tubuh selama 24 jam, hal pertama apa yang bakal kamu lakuin?",
			"Sebutkan 3 hal kecil hari ini yang bikin mood kamu membaik!",
			"Makanan apa yang wajib banget kita makan bareng pas ketemu nanti?",
		},
		"deep": {
			"Hal apa dalam hidupmu belakangan ini yang jarang kamu ceritain, tapi pengen aku tahu?",
			"Kapan terakhir kali kamu merasa benar-benar dipahami dan merasa aman sama aku?",
			"Apa ketakutan terbesar kamu soal LDR yang kadang masih suka muncul tiba-tiba?",
			"Di bagian mana dari hubungan kita yang menurutmu sudah jauh lebih dewasa dibanding awal kenal?",
			"Ada nggak satu kebiasaan komunikasiku yang kalau diperbaiki bakal bikin kamu jauh lebih nyaman?",
			"Bayangin 3 tahun dari sekarang, hari Minggu biasa kita berdua kelihatannya seperti apa?",
			"Apa satu hal yang bikin kamu bersyukur kita tetap bertahan sampai hari ini?",
		},
		"romantis": {
			"Kapan tepatnya momen pertama kamu sadar kalau kamu beneran jatuh cinta sama aku?",
			"Bagian mana dari suaraku atau caraku ngobrol yang paling bikin kamu tenang?",
			"Kalau kamu boleh mengulang satu hari yang pernah kita lewati bareng, hari mana yang kamu pilih?",
			"Ceritain satu detail kecil tentang aku yang kamu suka, tapi belum pernah kamu bilang langsung.",
			"Apa rencana kencan impian kita yang belum kesampaian sampai sekarang?",
			"Kalau sekarang aku ada tepat di depanmu, kalimat apa yang bakal kamu bisikin?",
			"Hal sederhana apa yang selalu bikin kamu merasa dicintai walau kita lagi jauh?",
		},
	}
	for mood, list := range honest {
		for idx, text := range list {
			out = append(out, QuestionRecord{
				ID:           fmt.Sprintf("hc-%s-%d", mood[:1], idx+1),
				GameID:       "honest-cards",
				Mood:         mood,
				QuestionText: text,
				Source:       "curated",
			})
		}
	}

	// 3. TRUTH OR DARE
	tod := map[string]map[string][]string{
		"santai": {
			"truth": {
				"Jujur, pernah nggak kamu pura-pura sudah tidur padahal masih scroll HP?",
				"Foto aku yang mana di galerimu yang menurutmu paling lucu atau paling favorit?",
				"Kapan terakhir kali kamu senyum-senyum sendiri di tempat umum gara-gara chat dariku?",
				"Apa kesan pertamamu tentang aku yang ternyata 100% salah setelah kenal dekat?",
				"Pernah nggak kamu cemburu sama hal sepele tapi gengsi buat bilang?",
			},
			"dare": {
				"Ucapin 3 pujian paling gombal buat aku dalam waktu 10 detik tanpa ketawa!",
				"Tirukan gaya bicaraku atau kalimat andalanku pas lagi cerita sesuatu.",
				"Nyanyikan 1 bait lagu cinta favoritmu dengan nada se-dramatis mungkin.",
				"Bikin panggilan sayang baru yang kocak dan pakai itu sampai 2 ronde berikutnya.",
				"Ceritain hari ini pakai gaya reporter berita TV yang super serius!",
			},
		},
		"deep": {
			"truth": {
				"Pernah nggak ada satu momen kamu ragu soal jarak, lalu apa yang bikin kamu tetap bertahan?",
				"Apa satu hal dari masa lalumu yang paling membentuk caramu mencintai sekarang?",
				"Hal apa yang paling kamu tunggu-tunggu tiap kali kita selesai ngobrol malam?",
				"Apa satu janji ke dirimu sendiri untuk hubungan kita tahun ini?",
				"Kapan kamu merasa paling bangga punya aku sebagai pasanganmu?",
			},
			"dare": {
				"Bilang 1 hal yang ingin kamu minta maafkan dan 1 hal yang ingin kamu syukuri tentang kita.",
				"Kirim satu pesan teks singkat penuh apresiasi ke WhatsApp-ku sekarang buat kubaca besok pagi.",
				"Tatap (atau fokus dengar suaraku) selama 15 detik lalu sebutin satu kata yang menggambarkan perasaanmu.",
				"Ceritain satu mimpimu yang pengen kamu wujudin bareng aku.",
				"Ucapkan terima kasih untuk satu hal spesifik yang aku lakuin minggu ini.",
			},
		},
		"romantis": {
			"truth": {
				"Hal romantis apa yang paling kamu pengen aku lakuin pas nanti kita ketemu?",
				"Mimpi paling manis apa yang pernah kamu alami dan ada aku di dalamnya?",
				"Menurutmu, apa kecocokan paling ajaib di antara kita berdua?",
				"Kapan terakhir kali kamu merasa kangen banget sampai hampir nangis?",
				"Kalau hubungan kita dijadikan judul film, judul apa yang paling pas?",
			},
			"dare": {
				`Kirim voice note 10 detik berisi kalimat "selamat malam" paling manis versi kamu.`,
				"Sebutkan 5 alasan kenapa kamu sayang sama aku tanpa boleh berhenti lama!",
				"Bacakan ulang chat lama kita yang paling manis menurutmu (kalau ingat, ceritain!).",
				"Buat 1 pantun romantis dadakan yang ada namaku di dalamnya.",
				"Tulis satu harapan manis kita di akhir tahun nanti lalu bacakan pelan-pelan.",
			},
		},
	}
	for mood, cats := range tod {
		for cat, list := range cats {
			for idx, text := range list {
				out = append(out, QuestionRecord{
					ID:           fmt.Sprintf("tod-%s-%s-%d", mood[:1], cat[:1], idx+1),
					GameID:       "truth-or-dare",
					Mood:         mood,
					Category:     cat,
					QuestionText: text,
					Source:       "curated",
				})
			}
		}
	}

	// 4. LOVE MATCH
	loveMatch := map[string][]struct {
		id     string
		prompt string
		optA   string
		optB   string
	}{
		"santai": {
			{"lm-s1", "Malam Minggu ideal buat kita berdua:", "Kulineran street food keliling kota", "Maraton film + pesan cemilan di rumah"},
			{"lm-s2", "Kalau liburan bareng, lebih pilih:", "Pantai santai lihat sunset", "Gunung / villa dingin minum kopi"},
			{"lm-s3", "Gaya ngobrol pas lagi LDR:", "Chat random sepanjang hari", "Teleponan panjang pas malam aja"},
			{"lm-s4", "Kalau masak bareng di dapur:", "Ikut resep rapi step-by-step", "Eksperimen bebas sesuai insting"},
			{"lm-s5", "Tipe kado yang lebih bikin seneng:", "Barang fungsional yang kepake tiap hari", "Kejutan buatan tangan + surat manis"},
			{"lm-s6", "Kalau bangun pagi di hari libur:", "Sarapan pagi cari bubur / kopi", "Tidur lagi sampai brunch siang"},
		},
		"deep": {
			{"lm-d1", "Saat hubungan lagi ada selisih paham:", "Bahas langsung malam itu juga", "Tenangin kepala dulu 1–2 jam baru ngobrol"},
			{"lm-d2", "Prioritas utama buat 2 tahun ke depan:", "Fokus nabung & karier dulu", "Banyakin momen ketemu & jalan bareng"},
			{"lm-d3", "Cara terbaik menyemangati pasangan yang capek:", "Dengerin curhat penuh empati", "Alihkan pikiran dengan hal lucu & ringan"},
			{"lm-d4", "Dalam mengambil keputusan besar berdua:", "Diskusi detail pakai daftar plus-minus", "Ikuti kata hati yang paling bikin tenang"},
			{"lm-d5", "Lingkungan tinggal impian nanti:", "Dekat pusat kota serba cepat", "Pinggir kota yang tenang & asri"},
			{"lm-d6", "Definisi sukses dalam hubungan menurutmu:", "Selalu jadi rumah yang aman & jujur", "Saling dorong tumbuh jadi versi terbaik"},
		},
		"romantis": {
			{"lm-r1", "Kencan virtual favorit sebelum tidur:", "Sleep call sampai ketiduran bareng", "Main game interaktif sambil ketawa"},
			{"lm-r2", "Kalau ketemu di bandara/stasiun setelah lama LDR:", "Peluk erat lama tanpa ngomong apa-apa", "Langsung ngoceh heboh & pegangan tangan"},
			{"lm-r3", "Kejutan manis yang paling bikin luluh:", "Tiba-tiba dikirimin makanan favorit", "Voice note manis mendadak di tengah hari"},
			{"lm-r4", "Kencan pertama yang pengen diulang lagi:", "Jalan kaki sore sambil jajan es krim", "Dinner hangat di tempat yang tenang"},
			{"lm-r5", "Foto berdua favorit untuk disimpan:", "Candid ketawa lepas tanpa pose", "Pose rapi estetik di photobooth"},
			{"lm-r6", "Panggilan sayang yang paling bikin salting:", "Panggilan unik bikinan kita sendiri", "Dipanggil nama asli dengan nada lembut"},
		},
	}
	for mood, list := range loveMatch {
		for _, item := range list {
			out = append(out, QuestionRecord{
				ID:           item.id,
				GameID:       "love-match",
				Mood:         mood,
				QuestionText: item.prompt,
				Options:      []string{item.optA, item.optB},
				Source:       "curated",
			})
		}
	}

	// 5. IQ DUEL
	iq := []struct {
		id      string
		cat     string
		q       string
		options []string
		correct int
		exp     string
	}{
		{"iq-1", "Pola Angka", "Lanjutkan pola deret angka berikut: 2, 6, 12, 20, 30, ...", []string{"38", "40", "42", "44"}, 2, "Selisihnya bertambah +2 tiap langkah (+4, +6, +8, +10, lalu +12 = 42)."},
		{"iq-2", "Logika Cepat", "Di sebuah lomba lari, kamu berhasil menyalip orang di posisi ke-2. Sekarang kamu di posisi ke berapa?", []string{"Posisi ke-1", "Posisi ke-2", "Posisi ke-3", "Seri di posisi ke-1"}, 1, "Kalau menyalip posisi ke-2, artinya kamu menggantikan posisinya di peringkat ke-2."},
		{"iq-3", "Hitung Cepat", "Harga 1 kopi dan 1 roti totalnya Rp22.000. Harga kopi Rp20.000 lebih mahal dari roti. Berapa harga roti?", []string{"Rp2.000", "Rp1.500", "Rp1.000", "Rp500"}, 2, "Roti Rp1.000 + Kopi Rp21.000 = Rp22.000 (selisih tepat Rp20.000)."},
		{"iq-4", "Trivia Dunia", "Planet mana di tata surya kita yang punya waktu rotasi (1 hari) paling lama dibanding 1 tahunnya?", []string{"Merkurius", "Venus", "Mars", "Neptunus"}, 1, "Venus berotasi sangat lambat (~243 hari Bumi) dibanding orbitnya (~225 hari Bumi)."},
		{"iq-5", "Teka-teki Waktu", "Kalau 3 mesin butuh 3 menit untuk membuat 3 kue, berapa menit waktu 100 mesin membuat 100 kue?", []string{"1 menit", "3 menit", "33 menit", "100 menit"}, 1, "Tiap 1 mesin membuat 1 kue dalam 3 menit secara bersamaan, jadi 100 mesin tetap 3 menit."},
		{"iq-6", "Pola Kata", "Mana yang TIDAK termasuk kelompok yang sama?", []string{"Biola", "Gitar", "Harpa", "Seruling"}, 3, "Biola, gitar, dan harpa adalah alat musik berdawai; seruling adalah alat musik tiup."},
		{"iq-7", "Logika Spasial", "Sebuah jam dinding menunjukkan pukul 03.15. Berapa sudut kecil antara jarum jam dan jarum menit?", []string{"0 derajat", "7,5 derajat", "15 derajat", "22,5 derajat"}, 1, "Pada 03.15, jarum menit di angka 3 (90°), sedangkan jarum jam sudah maju 1/4 jam = 7,5°."},
		{"iq-8", "Logika Harian", "Ayah Rina punya 4 anak: Nana, Nini, Nunu, dan ... siapa nama anak keempatnya?", []string{"Nene", "Nono", "Rina", "Nina"}, 2, `Jelas di awal kalimat: "Ayah Rina", jadi anak keempatnya adalah Rina sendiri!`},
	}
	for _, item := range iq {
		out = append(out, QuestionRecord{
			ID:           item.id,
			GameID:       "iq-duel",
			Mood:         "santai",
			Category:     item.cat,
			QuestionText: item.q,
			Options:      item.options,
			CorrectIndex: intPtr(item.correct),
			Explanation:  item.exp,
			Source:       "curated",
		})
	}

	return out
}

func (p *PostgresStore) SeedCuratedQuestions(ctx context.Context) error {
	if p == nil {
		return nil
	}
	seed := CuratedQuestionsSeed()
	var existing int
	if err := p.pool.QueryRow(ctx, `SELECT COUNT(*) FROM questions WHERE source = 'curated'`).Scan(&existing); err == nil && existing >= len(seed) {
		return nil
	}
	return p.saveQuestions(ctx, seed)
}

func (p *PostgresStore) SaveGeneratedQuestions(ctx context.Context, items []QuestionRecord) error {
	if p == nil || len(items) == 0 {
		return nil
	}
	return p.saveQuestions(ctx, items)
}

func (p *PostgresStore) saveQuestions(ctx context.Context, items []QuestionRecord) error {
	const q = `
INSERT INTO questions (
    id, game_id, mood, category, question_text, options_json,
    correct_index, explanation, source, topic_description
) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10)
ON CONFLICT (id) DO NOTHING;
`
	for _, item := range items {
		var optParam any
		if len(item.Options) > 0 {
			raw, err := json.Marshal(item.Options)
			if err == nil {
				optParam = string(raw)
			}
		}
		src := item.Source
		if src == "" {
			src = "curated"
		}
		mood := item.Mood
		if mood == "" {
			mood = "santai"
		}
		if _, err := p.pool.Exec(
			ctx,
			q,
			item.ID,
			item.GameID,
			mood,
			item.Category,
			item.QuestionText,
			optParam,
			item.CorrectIndex,
			item.Explanation,
			src,
			item.TopicDescription,
		); err != nil {
			return err
		}
	}
	return nil
}

func (p *PostgresStore) PickQuestionsFromBank(ctx context.Context, gameID, mood, category string, limit int) ([]QuestionRecord, error) {
	if p == nil || strings.TrimSpace(gameID) == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 20 {
		limit = 6
	}

	var (
		query string
		args  []any
	)
	if category != "" && mood != "" {
		query = `
SELECT id, game_id, mood, COALESCE(category, ''), question_text, COALESCE(options_json::text, ''),
       correct_index, COALESCE(explanation, ''), source, COALESCE(topic_description, '')
FROM questions
WHERE game_id = $1 AND mood = $2 AND category = $3
ORDER BY RANDOM()
LIMIT $4;`
		args = []any{gameID, mood, category, limit}
	} else if category != "" {
		query = `
SELECT id, game_id, mood, COALESCE(category, ''), question_text, COALESCE(options_json::text, ''),
       correct_index, COALESCE(explanation, ''), source, COALESCE(topic_description, '')
FROM questions
WHERE game_id = $1 AND category = $2
ORDER BY RANDOM()
LIMIT $3;`
		args = []any{gameID, category, limit}
	} else if mood != "" && gameID != "iq-duel" {
		query = `
SELECT id, game_id, mood, COALESCE(category, ''), question_text, COALESCE(options_json::text, ''),
       correct_index, COALESCE(explanation, ''), source, COALESCE(topic_description, '')
FROM questions
WHERE game_id = $1 AND mood = $2
ORDER BY RANDOM()
LIMIT $3;`
		args = []any{gameID, mood, limit}
	} else {
		query = `
SELECT id, game_id, mood, COALESCE(category, ''), question_text, COALESCE(options_json::text, ''),
       correct_index, COALESCE(explanation, ''), source, COALESCE(topic_description, '')
FROM questions
WHERE game_id = $1
ORDER BY RANDOM()
LIMIT $2;`
		args = []any{gameID, limit}
	}

	rows, err := p.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []QuestionRecord
	for rows.Next() {
		var r QuestionRecord
		var rawOpt string
		if err := rows.Scan(
			&r.ID,
			&r.GameID,
			&r.Mood,
			&r.Category,
			&r.QuestionText,
			&rawOpt,
			&r.CorrectIndex,
			&r.Explanation,
			&r.Source,
			&r.TopicDescription,
		); err != nil {
			return nil, err
		}
		if rawOpt != "" {
			_ = json.Unmarshal([]byte(rawOpt), &r.Options)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
