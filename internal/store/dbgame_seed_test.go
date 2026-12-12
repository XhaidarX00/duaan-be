package store

import "testing"

func TestLoadAll16DbgameDatasets(t *testing.T) {
	dbgameIDs := []string{
		"asahotak", "caklontong", "family100", "siapakahaku",
		"susunkata", "tebakbendera", "tebakbendera2", "tebakgambar",
		"tebakkabupaten", "tebakkalimat", "tebakkata", "tebakkimia",
		"tebaklagu", "tebaklirik", "tebaktebakan", "tekateki",
	}

	total := 0
	for _, id := range dbgameIDs {
		recs, err := loadDbgameRecords(id)
		if err != nil {
			t.Fatalf("failed loading %s: %v", id, err)
		}
		if len(recs) == 0 {
			t.Fatalf("expected non-empty records for %s", id)
		}
		total += len(recs)
	}
	if total < 10000 {
		t.Fatalf("expected > 10000 total questions across 16 datasets, got %d", total)
	}
}

func TestLoadAllBankData6000(t *testing.T) {
	recs, err := loadAllBankDataRecords()
	if err != nil {
		t.Fatalf("failed loading bank_data: %v", err)
	}
	if len(recs) != 6000 {
		t.Fatalf("expected 6000 records, got %d", len(recs))
	}
}
