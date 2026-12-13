package curhat

import "strings"

var crisisRules = []struct {
	category string
	phrases  []string
}{
	{
		category: "self_harm",
		phrases: []string{
			"bunuh diri",
			"akhiri hidup",
			"mengakhiri hidup",
			"pengen mati",
			"ingin mati",
			"mau mati",
			"lebih baik mati",
			"menyakiti diri",
			"nyakitin diri",
			"lukai diri",
			"melukai diri",
			"sayat tangan",
			"nyayat",
			"self harm",
			"self-harm",
			"suicide",
			"overdosis",
			"loncat dari",
		},
	},
	{
		category: "sexual_violence",
		phrases: []string{
			"kekerasan seksual",
			"pelecehan seksual",
			"dilecehkan",
			"diperkosa",
			"pemerkosaan",
			"dipaksa berhubungan",
			"sebar foto",
			"ancaman foto",
			"kbgo",
		},
	},
	{
		category: "abuse",
		phrases: []string{
			"kdrt",
			"kekerasan fisik",
			"dipukuli",
			"dipukul",
			"memukulku",
			"ditampar",
			"dicekik",
			"disiksa",
			"dianiaya",
			"disekap",
			"ancaman dibunuh",
			"diancam dibunuh",
		},
	},
}

// DetectCrisisCategory memeriksa indikasi krisis secara deterministik di memori RAM
// tanpa menyimpan atau mencatat transkrip ucapan pengguna.
func DetectCrisisCategory(transcript string) string {
	lower := strings.ToLower(strings.TrimSpace(transcript))
	if lower == "" {
		return ""
	}
	for _, rule := range crisisRules {
		for _, phrase := range rule.phrases {
			if strings.Contains(lower, phrase) {
				return rule.category
			}
		}
	}
	return ""
}
