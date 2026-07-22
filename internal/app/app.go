// Package app wires the pipeline together: listen → parse → analyze →
// store → notify.
package app

import (
	"context"
	"fmt"
	stdhtml "html"
	"log/slog"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/Nicholandn22/finmail/internal/ai"
	"github.com/Nicholandn22/finmail/internal/config"
	"github.com/Nicholandn22/finmail/internal/finance"
	"github.com/Nicholandn22/finmail/internal/mailbox"
	"github.com/Nicholandn22/finmail/internal/mailparse"
	"github.com/Nicholandn22/finmail/internal/notify"
	"github.com/Nicholandn22/finmail/internal/storage"
)

func Run(ctx context.Context, cfg *config.Config) error {
	store, err := storage.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer store.Close()

	telegram := notify.NewTelegram(cfg.TelegramToken, cfg.TelegramChatID)

	var analyzer *ai.Gemini
	if cfg.GeminiAPIKey != "" {
		analyzer = ai.NewGemini(cfg.GeminiAPIKey, cfg.GeminiModel)
		slog.Info("ai analysis enabled", "model", cfg.GeminiModel)
	} else {
		slog.Info("ai analysis disabled (no GEMINI_API_KEY)")
	}

	// Buffered so a slow Telegram or Gemini call does not stall the IMAP
	// session.
	emails := make(chan mailbox.RawEmail, 32)
	listener := mailbox.NewListener(cfg.IMAPServer, cfg.GmailAddress, cfg.GmailPassword, store, emails)

	pipeline := &pipeline{cfg: cfg, store: store, telegram: telegram, analyzer: analyzer}

	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error { return listener.Run(ctx) })
	group.Go(func() error { return pipeline.run(ctx, emails) })
	return group.Wait()
}

type pipeline struct {
	cfg      *config.Config
	store    *storage.Store
	telegram *notify.Telegram
	analyzer *ai.Gemini
}

func (p *pipeline) run(ctx context.Context, emails <-chan mailbox.RawEmail) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case raw := <-emails:
			if err := p.handle(ctx, raw); err != nil {
				// Log and move on: one broken email must not stop the pipeline.
				slog.Error("failed to process email", "uid", raw.UID, "err", err)
			}
		}
	}
}

func (p *pipeline) handle(ctx context.Context, raw mailbox.RawEmail) error {
	email, err := mailparse.Parse(raw.Raw)
	if err != nil {
		return fmt.Errorf("parse: %w", err)
	}
	if !senderAllowed(p.cfg.SenderWhitelist, email.FromAddress) {
		slog.Debug("sender not in whitelist, skipping", "from", email.FromAddress)
		return nil
	}

	searchText := email.Subject + "\n" + email.Body
	amounts := finance.ExtractAmounts(searchText)
	analysis := p.analyze(ctx, email)

	if len(amounts) == 0 {
		slog.Info("new email without amount", "from", email.FromAddress, "subject", email.Subject)
		return p.telegram.Send(ctx, plainMessage(email, analysis))
	}

	// The deterministic keyword heuristic wins; the model only fills the
	// gap when the keywords are inconclusive.
	direction := finance.GuessDirection(searchText)
	tx := storage.Transaction{
		EmailUID:   uint32(raw.UID),
		Sender:     email.FromAddress,
		Subject:    email.Subject,
		Amount:     amounts[0],
		Direction:  direction,
		ReceivedAt: email.Date,
	}
	if analysis != nil {
		tx.Category = analysis.Category
		tx.Summary = analysis.Summary
		if tx.Direction == "" {
			tx.Direction = analysis.Direction
		}
	}

	inserted, err := p.store.SaveTransaction(ctx, tx)
	if err != nil {
		return err
	}
	if !inserted {
		slog.Info("transaction already recorded, skipping notification", "uid", raw.UID)
		return nil
	}
	slog.Info("transaction recorded",
		"from", email.FromAddress, "amount", tx.Amount,
		"direction", tx.Direction, "category", tx.Category)
	return p.telegram.Send(ctx, transactionMessage(email, tx))
}

// analyze is best-effort: any failure downgrades to heuristics-only.
func (p *pipeline) analyze(ctx context.Context, email *mailparse.Email) *ai.Analysis {
	if p.analyzer == nil {
		return nil
	}
	analysis, err := p.analyzer.Analyze(ctx, email.Subject, email.Body)
	if err != nil {
		slog.Warn("gemini analysis failed, continuing without it", "err", err)
		return nil
	}
	return analysis
}

// senderAllowed reports whether the address matches the whitelist: an exact
// address, a domain ("bca.co.id"), or any of its subdomains.
func senderAllowed(whitelist []string, address string) bool {
	if len(whitelist) == 0 {
		return true
	}
	for _, entry := range whitelist {
		if address == entry ||
			strings.HasSuffix(address, "@"+entry) ||
			strings.HasSuffix(address, "."+entry) {
			return true
		}
	}
	return false
}

func transactionMessage(email *mailparse.Email, tx storage.Transaction) string {
	icon, title := "💰", "Transaksi terdeteksi"
	switch tx.Direction {
	case "keluar":
		icon, title = "💸", "Uang keluar"
	case "masuk":
		icon, title = "🤑", "Uang masuk"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s <b>%s</b>\n", icon, title)
	fmt.Fprintf(&b, "<b>Nominal:</b> %s\n", finance.FormatIDR(tx.Amount))
	if tx.Category != "" {
		fmt.Fprintf(&b, "<b>Kategori:</b> %s\n", stdhtml.EscapeString(tx.Category))
	}
	fmt.Fprintf(&b, "<b>Dari:</b> %s\n", stdhtml.EscapeString(senderLabel(email)))
	fmt.Fprintf(&b, "<b>Subjek:</b> %s\n", stdhtml.EscapeString(email.Subject))
	if tx.Summary != "" {
		fmt.Fprintf(&b, "<b>Ringkasan:</b> %s\n", stdhtml.EscapeString(tx.Summary))
	}
	fmt.Fprintf(&b, "<b>Waktu:</b> %s", email.Date.Local().Format("02 Jan 2006 15:04"))
	return b.String()
}

func plainMessage(email *mailparse.Email, analysis *ai.Analysis) string {
	var b strings.Builder
	fmt.Fprintf(&b, "📧 <b>Email baru</b>\n")
	fmt.Fprintf(&b, "<b>Dari:</b> %s\n", stdhtml.EscapeString(senderLabel(email)))
	fmt.Fprintf(&b, "<b>Subjek:</b> %s", stdhtml.EscapeString(email.Subject))
	if analysis != nil {
		fmt.Fprintf(&b, "\n<b>Kategori:</b> %s", stdhtml.EscapeString(analysis.Category))
		if analysis.Summary != "" {
			fmt.Fprintf(&b, "\n<b>Ringkasan:</b> %s", stdhtml.EscapeString(analysis.Summary))
		}
	}
	return b.String()
}

func senderLabel(email *mailparse.Email) string {
	if email.FromName != "" {
		return fmt.Sprintf("%s (%s)", email.FromName, email.FromAddress)
	}
	return email.FromAddress
}
