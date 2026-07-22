// Package mailparse turns a raw RFC 5322 message into the few fields the
// pipeline cares about.
package mailparse

import (
	"bytes"
	"fmt"
	stdhtml "html"
	"io"
	"regexp"
	"strings"
	"time"

	_ "github.com/emersion/go-message/charset" // register non-UTF-8 decoders
	"github.com/emersion/go-message/mail"
)

// maxBodyBytes caps how much of a single part is read; marketing emails
// can be huge and we only need enough text to find a transaction amount.
const maxBodyBytes = 256 << 10 // 256 KiB

type Email struct {
	FromAddress string // lowercase, e.g. "no-reply@bca.co.id"
	FromName    string
	Subject     string
	Date        time.Time
	Body        string // best-effort plain text
}

func Parse(raw []byte) (*Email, error) {
	reader, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("read message: %w", err)
	}

	email := &Email{}
	if from, err := reader.Header.AddressList("From"); err == nil && len(from) > 0 {
		email.FromAddress = strings.ToLower(from[0].Address)
		email.FromName = from[0].Name
	}
	email.Subject, _ = reader.Header.Subject()
	if date, err := reader.Header.Date(); err == nil && !date.IsZero() {
		email.Date = date
	} else {
		email.Date = time.Now()
	}

	var plain, html string
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			// One unreadable part should not discard the whole email.
			break
		}
		header, ok := part.Header.(*mail.InlineHeader)
		if !ok {
			continue // skip attachments
		}
		contentType, _, err := header.ContentType()
		if err != nil {
			continue
		}
		content, err := io.ReadAll(io.LimitReader(part.Body, maxBodyBytes))
		if err != nil {
			continue
		}
		switch contentType {
		case "text/plain":
			if plain == "" {
				plain = string(content)
			}
		case "text/html":
			if html == "" {
				html = string(content)
			}
		}
		if plain != "" {
			break // plain text is all we need
		}
	}

	if plain != "" {
		email.Body = normalizeWhitespace(plain)
	} else {
		email.Body = htmlToText(html)
	}
	return email, nil
}

var (
	scriptOrStyleRe = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	tagRe           = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe         = regexp.MustCompile(`[ \t]+`)
	blankLineRe     = regexp.MustCompile(`\n{3,}`)
)

// htmlToText is a deliberately small fallback for HTML-only emails: strip
// scripts/styles and tags, decode entities, tidy the whitespace.
func htmlToText(html string) string {
	if html == "" {
		return ""
	}
	text := scriptOrStyleRe.ReplaceAllString(html, " ")
	text = tagRe.ReplaceAllString(text, " ")
	text = stdhtml.UnescapeString(text)
	// Non-breaking spaces would break amount matching ("Rp 50.000").
	text = strings.ReplaceAll(text, "\u00a0", " ")
	return normalizeWhitespace(text)
}

func normalizeWhitespace(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = spaceRe.ReplaceAllString(s, " ")
	s = blankLineRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
