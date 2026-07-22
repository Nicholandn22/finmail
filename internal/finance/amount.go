// Package finance extracts transaction details from email text.
package finance

import (
	"regexp"
	"strconv"
	"strings"
)

// amountRe matches Indonesian and international rupiah formats:
// "Rp 50.000", "Rp50.000,00", "Rp. 125.000", "IDR 1,500,000", "Rp 6500".
var amountRe = regexp.MustCompile(`(?i)\b(?:rp\.?|idr)\s*:?\s*([0-9][0-9.,]*)`)

// ExtractAmounts returns every distinct rupiah amount found in text, in
// order of appearance. HTML emails often repeat the same amount several
// times, so duplicates are collapsed.
func ExtractAmounts(text string) []int64 {
	matches := amountRe.FindAllStringSubmatch(text, -1)
	seen := make(map[int64]struct{}, len(matches))
	var amounts []int64
	for _, match := range matches {
		value, ok := parseAmount(match[1])
		if !ok {
			continue
		}
		if _, dup := seen[value]; dup {
			continue
		}
		seen[value] = struct{}{}
		amounts = append(amounts, value)
	}
	return amounts
}

// parseAmount converts a raw string like "1.500.000,00" or "1,500,000" to
// whole rupiah. Rupiah has no commonly used decimal digits, so a trailing
// group of 1-2 digits after the last separator is treated as decimals and
// dropped; groups of 3 are thousands separators.
func parseAmount(raw string) (int64, bool) {
	raw = strings.Trim(raw, ".,")
	if raw == "" {
		return 0, false
	}

	if lastSep := strings.LastIndexAny(raw, ".,"); lastSep != -1 && len(raw)-lastSep-1 <= 2 {
		raw = raw[:lastSep] // drop the decimal part
	}

	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, raw)

	value, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || value == 0 {
		return 0, false
	}
	return value, true
}

// Keyword lists are heuristics tuned for Indonesian bank and e-wallet
// notifications; extend them as your own emails demand.
var (
	expenseKeywords = []string{
		"pembayaran", "pembelian", "berhasil dibayar", "transfer keluar",
		"penarikan", "tagihan", "debit",
	}
	incomeKeywords = []string{
		"dana masuk", "transfer masuk", "menerima", "diterima",
		"refund", "cashback", "kredit",
	}
)

// GuessDirection labels a transaction as "keluar" (money out) or "masuk"
// (money in). An empty string means unknown; treat it as a hint, not truth.
// Expense keywords win because phrases like "pembayaran diterima" describe
// a merchant receiving the user's money.
func GuessDirection(text string) string {
	lower := strings.ToLower(text)
	for _, keyword := range expenseKeywords {
		if strings.Contains(lower, keyword) {
			return "keluar"
		}
	}
	for _, keyword := range incomeKeywords {
		if strings.Contains(lower, keyword) {
			return "masuk"
		}
	}
	return ""
}

// FormatIDR renders 1500000 as "Rp 1.500.000".
func FormatIDR(amount int64) string {
	digits := strconv.FormatInt(amount, 10)
	var b strings.Builder
	for i, digit := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(digit)
	}
	return "Rp " + b.String()
}
