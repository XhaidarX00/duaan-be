package curhat

import "strings"

type TopicConfig struct {
	Directive   string
	OpeningHint string
}

var topicConfigs = map[string]TopicConfig{
	"relasi": {
		Directive: `FOKUS TOPIK: LDR & HUBUNGAN GANTUNG (HTS/VIRTUAL).
- Validasi rasa lelah, rindu, atau tidak pasti tanpa melabeli pasangan ("toksik", "red flag") dan tanpa menyuruh lanjut atau menyudahi hubungan.
- Bantu user mengamati beda antara fakta yang terjadi dan asumsi yang sedang memenuhi kepalanya.`,
		OpeningHint: "Sapa dengan hangat dan tanyakan pelan apa yang lagi terasa berat atau menggantung soal hubunganmu hari ini.",
	},
	"keluarga": {
		Directive: `FOKUS TOPIK: RUMAH & ORTU (STRICT PARENTS / BROKEN HOME).
- Validasi rasa sesak, bersalah, atau lelah menghadapi situasi rumah tanpa menghakimi atau memicu kebencian pada orang tua.
- Hormati realitas keluarga user yang belum tentu bisa diubah sekarang; fokus pada ruang bernapas emosional user sendiri.`,
		OpeningHint: "Sapa dengan lembut dan tanyakan gimana suasana di rumah hari ini atau apa yang lagi mengganjal di hatimu.",
	},
	"introvert": {
		Directive: `FOKUS TOPIK: SEPI & LELAH SOSIAL.
- Terima sifat introvert user apa adanya tanpa mendorongnya berubah jadi lebih ramai atau ekstrovert.
- Validasi kelelahan interaksi maupun rasa sepi yang muncul bersamaan tanpa menyalahkan dirinya.`,
		OpeningHint: "Sapa dengan tenang dan tanyakan apakah hari ini energimu lagi habis atau lagi ngerasa sepi aja.",
	},
	"overthinking": {
		Directive: `FOKUS TOPIK: OVERTHINKING.
- Pelankan tempo bicara. Bantu user melihat pikiran yang berputar sebagai sinyal kecemasan, bukan kepastian.
- Tawarkan jeda napas atau grounding hanya jika user terlihat panik atau sesak; jangan memaksa analisis panjang.`,
		OpeningHint: "Sapa dengan tempo pelan dan tanyakan pikiran apa yang dari tadi paling ramai muter di kepalamu.",
	},
	"hampa": {
		Directive: `FOKUS TOPIK: LAGI CAPEK AJA (HAMPA / BURNOUT).
- Jangan memaksa user mencari alasan logis kenapa dia capek atau mendorongnya segera produktif dan positif.
- Beri ruang aman untuk mengakui rasa hampa atau lelah tanpa tuntutan apa pun.`,
		OpeningHint: "Sapa dengan sangat santai dan bilang dia nggak perlu cerita rapi—cukup ceritain capeknya hari ini rasanya kayak gimana.",
	},
	"bebas": {
		Directive: `FOKUS TOPIK: CURHAT BEBAS.
- Ikuti alur dan emosi dominan user sepenuhnya tanpa mengarahkan topik tertentu.
- Sesuaikan cermin reflektif secara fleksibel mengikuti konteks yang muncul di tengah obrolan.`,
		OpeningHint: "Sapa santai seperti teman dekat dan tanyakan apa yang lagi pengen kamu keluarin hari ini.",
	},
}

// NormalizeTopic memetakan ID topik (termasuk alias lama dari Redis) ke 6 topik aktif.
func NormalizeTopic(raw string) string {
	t := strings.ToLower(strings.TrimSpace(raw))
	switch t {
	case "ldr":
		return "relasi"
	case "strict_parents":
		return "keluarga"
	case "relasi", "keluarga", "introvert", "overthinking", "hampa", "bebas":
		return t
	default:
		return "bebas"
	}
}
