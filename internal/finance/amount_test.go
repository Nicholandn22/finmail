package finance

import (
	"slices"
	"testing"
)

func TestExtractAmounts(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []int64
	}{
		{"indonesian thousands", "Pembayaran Rp 50.000 berhasil", []int64{50000}},
		{"with decimals", "Total: Rp50.000,00", []int64{50000}},
		{"english grouping", "You paid IDR 1,500,000", []int64{1500000}},
		{"no separator", "Biaya admin Rp 6500", []int64{6500}},
		{"rp with dot", "Total Rp. 125.000", []int64{125000}},
		{"duplicates collapsed", "Rp 10.000 ... total Rp 10.000", []int64{10000}},
		{"multiple amounts", "Harga Rp 95.000, ongkir Rp 10.000", []int64{95000, 10000}},
		{"mixed separators", "Rp 1.234.567,89", []int64{1234567}},
		{"lowercase", "kamu bayar rp 25.000", []int64{25000}},
		{"no amount", "Halo, ini newsletter mingguan", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExtractAmounts(tt.text); !slices.Equal(got, tt.want) {
				t.Errorf("ExtractAmounts(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

func TestGuessDirection(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{"Pembayaran QRIS berhasil", "keluar"},
		{"Tagihan listrik bulan Juli", "keluar"},
		{"Kamu menerima transfer dari Budi", "masuk"},
		{"Cashback 10% sudah masuk", "masuk"},
		{"Newsletter promo spesial", ""},
	}
	for _, tt := range tests {
		if got := GuessDirection(tt.text); got != tt.want {
			t.Errorf("GuessDirection(%q) = %q, want %q", tt.text, got, tt.want)
		}
	}
}

func TestFormatIDR(t *testing.T) {
	tests := map[int64]string{
		500:      "Rp 500",
		6500:     "Rp 6.500",
		50000:    "Rp 50.000",
		1500000:  "Rp 1.500.000",
		12345678: "Rp 12.345.678",
	}
	for amount, want := range tests {
		if got := FormatIDR(amount); got != want {
			t.Errorf("FormatIDR(%d) = %q, want %q", amount, got, want)
		}
	}
}
