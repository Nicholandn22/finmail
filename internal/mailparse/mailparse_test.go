package mailparse

import (
	"strings"
	"testing"
)

func TestParsePlainText(t *testing.T) {
	raw := strings.Join([]string{
		"From: BCA <No-Reply@bca.co.id>",
		"Subject: Notifikasi Transaksi",
		"Date: Tue, 22 Jul 2026 10:00:00 +0700",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"Pembayaran Rp 50.000 berhasil.",
		"",
	}, "\r\n")

	email, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if email.FromAddress != "no-reply@bca.co.id" {
		t.Errorf("FromAddress = %q, want lowercase address", email.FromAddress)
	}
	if email.FromName != "BCA" {
		t.Errorf("FromName = %q, want %q", email.FromName, "BCA")
	}
	if email.Subject != "Notifikasi Transaksi" {
		t.Errorf("Subject = %q", email.Subject)
	}
	if !strings.Contains(email.Body, "Rp 50.000") {
		t.Errorf("Body = %q, expected it to contain the amount", email.Body)
	}
}

func TestParseHTMLFallback(t *testing.T) {
	raw := strings.Join([]string{
		"From: GoPay <noreply@gopay.co.id>",
		"Subject: Pembayaran Berhasil",
		"Content-Type: text/html; charset=utf-8",
		"",
		"<html><body><style>p{color:red}</style>" +
			"<p>Total: <b>Rp&nbsp;25.000</b></p></body></html>",
		"",
	}, "\r\n")

	email, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if strings.Contains(email.Body, "<") {
		t.Errorf("Body still contains HTML tags: %q", email.Body)
	}
	if strings.Contains(email.Body, "color:red") {
		t.Errorf("Body still contains CSS: %q", email.Body)
	}
	// &nbsp; must become a regular space so the amount regex can match.
	if !strings.Contains(email.Body, "Rp 25.000") {
		t.Errorf("Body = %q, expected it to contain %q", email.Body, "Rp 25.000")
	}
}
