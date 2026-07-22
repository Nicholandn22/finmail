package app

import "testing"

func TestSenderAllowed(t *testing.T) {
	whitelist := []string{"bca.co.id", "notifikasi@jago.com"}
	tests := []struct {
		address string
		want    bool
	}{
		{"no-reply@bca.co.id", true},
		{"info@mail.bca.co.id", true}, // subdomain of a whitelisted domain
		{"notifikasi@jago.com", true}, // exact address entry
		{"promo@jago.com", false},     // same domain, different address
		{"phishing@bca.co.id.evil.com", false},
		{"random@gmail.com", false},
	}
	for _, tt := range tests {
		if got := senderAllowed(whitelist, tt.address); got != tt.want {
			t.Errorf("senderAllowed(%q) = %v, want %v", tt.address, got, tt.want)
		}
	}

	if !senderAllowed(nil, "anyone@example.com") {
		t.Error("empty whitelist should allow every sender")
	}
}
