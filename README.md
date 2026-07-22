# 📬 finmail

**Real-time personal finance tracker that turns bank notification emails
into Telegram alerts — built in Go, from raw IMAP to AI-enriched
notifications, with zero web frameworks.**

finmail keeps a persistent IMAP IDLE connection to a Gmail inbox. The
moment a bank or e-wallet notification lands (BCA, GoPay, OVO, …), it
extracts the rupiah amount, classifies the money flow, optionally asks
Gemini for a category and one-sentence summary, records the transaction in
SQLite, and pushes a Telegram message — typically within seconds, with no
polling.

```
┌────────┐  IMAP IDLE   ┌──────────┐   channel   ┌───────────┐
│ Gmail  │ ───────────► │ Listener │ ──────────► │ Processor │
└────────┘  (push, no   └──────────┘  (buffered) └─────┬─────┘
             polling)    goroutine #1    goroutine #2  │
                                    ┌──────────┬───────┴───┬──────────┐
                                    ▼          ▼           ▼          ▼
                                parse MIME  Gemini      SQLite    Telegram
                                + amounts  (optional) (dedup,WAL)  Bot API
```

Example notification:

> 💸 **Uang keluar**
> **Nominal:** Rp 50.000
> **Kategori:** makanan
> **Dari:** BCA (no-reply@bca.co.id)
> **Subjek:** Notifikasi Transaksi
> **Ringkasan:** Pembayaran QRIS ke Kopi Kenangan sebesar Rp 50.000.
> **Waktu:** 22 Jul 2026 22:08

## Why this project is interesting (the Go parts)

This is deliberately a **standard-library-first** codebase — no web
framework, no ORM, no heavyweight SDKs. The interesting problems are solved
with Go primitives:

- **Concurrency as architecture.** Two goroutines — an IMAP listener and a
  processing pipeline — communicate over one buffered channel and share a
  lifetime via `errgroup` + `context`. A slow Telegram or Gemini call can
  never stall the mail session; cancelling one context tears everything
  down cleanly on SIGINT/SIGTERM.
- **A long-lived protocol connection done properly.** IMAP IDLE gives push
  behavior without polling, but the real work is the failure handling:
  re-issuing IDLE every 20 minutes (Gmail's limit), reconnecting with
  exponential backoff that resets after a healthy session, and surviving
  Gmail renumbering its UIDs (`UIDVALIDITY`) without replaying old mail.
- **Crash-safe, restart-safe state.** The sync cursor lives in SQLite; on
  startup the listener fetches everything it missed while offline, and a
  `UNIQUE` constraint plus `ON CONFLICT DO NOTHING` makes redelivery
  harmless. Kill it at any point and nothing is double-notified.
- **Small interfaces at the boundaries.** The listener depends on a
  two-method `StateStore` interface, not on the storage package — no import
  cycles, trivially mockable.
- **Defensive parsing of hostile input.** Emails are arbitrary MIME:
  charset decoding, quoted-printable, HTML-only bodies, non-breaking
  spaces inside "Rp 50.000". Amount extraction handles Indonesian and
  international separators ("Rp50.000,00" vs "IDR 1,500,000") with
  table-driven tests for every format.
- **LLM output treated as untrusted input.** Gemini is forced through a
  JSON response schema, then re-validated in code — a hallucinated category
  can never reach the database. No API key (or any API failure) and the
  pipeline degrades gracefully to pure heuristics.
- **Security hygiene throughout.** Secrets only via env, API key in a
  header (never a loggable URL), parameterized SQL, HTML-escaped Telegram
  output, bounded reads (`io.LimitReader`) on every external payload,
  `BODY.PEEK` so the inbox is never mutated, and a whitelist matcher with
  an explicit test that `bca.co.id.evil.com` does not pass.
- **Deployment without cgo.** The SQLite driver is pure Go, so
  `CGO_ENABLED=0` produces a fully static binary — the Docker image is a
  multi-stage build into a bare Alpine layer.

## Quick start

**Prerequisites:** Go 1.22+, a Gmail account with 2-Step Verification, a
Telegram account.

**1. Gmail App Password** — enable 2FA, then create one at
[myaccount.google.com/apppasswords](https://myaccount.google.com/apppasswords).

**2. Telegram bot** — chat [@BotFather](https://t.me/BotFather) →
`/newbot` → copy the token. Send your new bot any message, then open
`https://api.telegram.org/bot<TOKEN>/getUpdates` and copy
`"chat":{"id":…}`.

**3. (Optional) Gemini key** — free at
[aistudio.google.com/apikey](https://aistudio.google.com/apikey). Skip it
and finmail runs on deterministic heuristics only.

**4. Run**

```sh
cp .env.example .env    # fill in your credentials
make run                # or: go run ./cmd/finmail
```

Send yourself an email containing "Pembayaran Rp 50.000" and watch the
Telegram notification arrive.

### Docker (24/7)

```sh
docker compose up -d --build
```

State persists in `./data/`, and `restart: unless-stopped` brings the
container back after crashes and reboots. The same compose file works on
any VPS.

## Configuration

| Variable             | Required | Description                                          |
| -------------------- | -------- | ---------------------------------------------------- |
| `GMAIL_ADDRESS`      | yes      | Gmail account to watch                               |
| `GMAIL_APP_PASSWORD` | yes      | Google App Password (spaces are stripped)            |
| `TELEGRAM_BOT_TOKEN` | yes      | Bot token from @BotFather                            |
| `TELEGRAM_CHAT_ID`   | yes      | Chat that receives notifications                     |
| `SENDER_WHITELIST`   | no       | Comma-separated addresses/domains; empty = all mail  |
| `GEMINI_API_KEY`     | no       | Enables AI category & summary; empty = disabled      |
| `GEMINI_MODEL`       | no       | Default `gemini-flash-latest`                        |
| `IMAP_SERVER`        | no       | Default `imap.gmail.com:993`                         |
| `DB_PATH`            | no       | SQLite file, default `finmail.db`                    |

## Project layout

```
cmd/finmail/        entrypoint: config, signals, wiring
internal/app/       pipeline orchestration (errgroup, filtering, messages)
internal/ai/        Gemini client + response validation
internal/config/    environment configuration
internal/finance/   rupiah amount extraction & direction heuristics
internal/mailbox/   IMAP IDLE listener, reconnect logic, sync cursor
internal/mailparse/ MIME → plain text (charset-aware, HTML fallback)
internal/notify/    Telegram Bot API client with retry
internal/storage/   SQLite persistence + idempotent migrations
```

## Development

```sh
make test   # table-driven unit tests (parsers, whitelist, AI validation)
make vet    # static analysis
make build  # static binary in bin/finmail
```

## Roadmap

- [ ] `/rekap` bot command — monthly spending summary per category
- [ ] Gmail API + OAuth2 (`gmail.readonly`) as an IMAP alternative
- [ ] Per-sender category rules that override the model
