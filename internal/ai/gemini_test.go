package ai

import "testing"

func TestParseAnalysis(t *testing.T) {
	analysis, err := parseAnalysis(
		`{"kategori":"makanan","ringkasan":"Pembayaran GoFood Rp 50.000.","arah":"keluar"}`)
	if err != nil {
		t.Fatalf("parseAnalysis returned error: %v", err)
	}
	if analysis.Category != "makanan" || analysis.Direction != "keluar" {
		t.Errorf("got %+v, want category=makanan direction=keluar", analysis)
	}
	if analysis.Summary == "" {
		t.Error("summary should not be empty")
	}
}

func TestParseAnalysisSanitizesInvalidValues(t *testing.T) {
	analysis, err := parseAnalysis(
		`{"kategori":"kategori-ngawur","ringkasan":"  x  ","arah":"tidak_diketahui"}`)
	if err != nil {
		t.Fatalf("parseAnalysis returned error: %v", err)
	}
	if analysis.Category != "lainnya" {
		t.Errorf("invalid category should fall back to lainnya, got %q", analysis.Category)
	}
	if analysis.Direction != "" {
		t.Errorf("non-transaction direction should become empty, got %q", analysis.Direction)
	}
	if analysis.Summary != "x" {
		t.Errorf("summary should be trimmed, got %q", analysis.Summary)
	}
}

func TestParseAnalysisRejectsInvalidJSON(t *testing.T) {
	if _, err := parseAnalysis("bukan json"); err == nil {
		t.Error("expected error for invalid JSON")
	}
}
