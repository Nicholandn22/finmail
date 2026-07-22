// Package mailbox maintains a persistent IMAP connection to Gmail and
// streams newly arrived emails to the rest of the pipeline.
package mailbox

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// idleRefresh is how long a single IDLE command may run. RFC 2177 asks
// clients to re-issue IDLE at least every 29 minutes; Gmail is stricter,
// so we stay well under that.
const idleRefresh = 20 * time.Minute

// RawEmail is one fetched message, exactly as stored on the server.
type RawEmail struct {
	UID imap.UID
	Raw []byte
}

// StateStore persists which messages have already been seen so restarts
// do not replay the whole mailbox.
type StateStore interface {
	LoadIMAPState() (uidValidity, lastUID uint32, found bool, err error)
	SaveIMAPState(uidValidity, lastUID uint32) error
}

type Listener struct {
	server   string
	username string
	password string
	state    StateStore

	out     chan<- RawEmail
	newMail chan struct{}

	uidValidity uint32
	lastUID     imap.UID
}

func NewListener(server, username, password string, state StateStore, out chan<- RawEmail) *Listener {
	return &Listener{
		server:   server,
		username: username,
		password: password,
		state:    state,
		out:      out,
		newMail:  make(chan struct{}, 1),
	}
}

// Run keeps a session alive until ctx is cancelled, reconnecting with
// exponential backoff whenever the connection drops.
func (l *Listener) Run(ctx context.Context) error {
	backoff := time.Second
	for {
		started := time.Now()
		err := l.session(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// A session that survived a while earns a fresh backoff.
		if time.Since(started) > time.Minute {
			backoff = time.Second
		}
		slog.Error("imap session ended, reconnecting", "err", err, "retry_in", backoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return ctx.Err()
		}
		backoff = min(backoff*2, 2*time.Minute)
	}
}

func (l *Listener) session(ctx context.Context) error {
	options := &imapclient.Options{
		UnilateralDataHandler: &imapclient.UnilateralDataHandler{
			Mailbox: func(data *imapclient.UnilateralDataMailbox) {
				if data.NumMessages == nil {
					return
				}
				// Non-blocking: one pending wake-up is enough.
				select {
				case l.newMail <- struct{}{}:
				default:
				}
			},
		},
	}

	client, err := imapclient.DialTLS(l.server, options)
	if err != nil {
		return fmt.Errorf("dial %s: %w", l.server, err)
	}
	defer client.Close()

	if err := client.Login(l.username, l.password).Wait(); err != nil {
		return fmt.Errorf("login: %w", err)
	}
	selected, err := client.Select("INBOX", nil).Wait()
	if err != nil {
		return fmt.Errorf("select inbox: %w", err)
	}
	if err := l.restoreCursor(selected); err != nil {
		return err
	}
	slog.Info("connected to imap", "server", l.server, "last_uid", l.lastUID)

	for {
		if err := l.fetchNew(ctx, client); err != nil {
			return err
		}
		if err := l.idle(ctx, client); err != nil {
			return err
		}
	}
}

func (l *Listener) restoreCursor(selected *imap.SelectData) error {
	validity, last, found, err := l.state.LoadIMAPState()
	if err != nil {
		return fmt.Errorf("load imap state: %w", err)
	}
	l.uidValidity = selected.UIDValidity
	if found && validity == selected.UIDValidity {
		l.lastUID = imap.UID(last)
		return nil
	}
	// First run, or the server reset its UID numbering: start from the
	// current end of the mailbox instead of replaying old email.
	l.lastUID = 0
	if selected.UIDNext > 0 {
		l.lastUID = selected.UIDNext - 1
	}
	return l.state.SaveIMAPState(l.uidValidity, uint32(l.lastUID))
}

func (l *Listener) fetchNew(ctx context.Context, client *imapclient.Client) error {
	var set imap.UIDSet
	set.AddRange(l.lastUID+1, 0) // 0 acts as "*" (highest UID)

	fetchOptions := &imap.FetchOptions{
		UID: true,
		// Peek keeps the email marked unread in the Gmail UI.
		BodySection: []*imap.FetchItemBodySection{{Peek: true}},
	}
	messages, err := client.Fetch(set, fetchOptions).Collect()
	if err != nil {
		return fmt.Errorf("fetch new messages: %w", err)
	}
	sort.Slice(messages, func(i, j int) bool { return messages[i].UID < messages[j].UID })

	for _, msg := range messages {
		// "N:*" where N is past the end of the mailbox echoes the last
		// message back; skip anything already processed.
		if msg.UID <= l.lastUID {
			continue
		}
		if raw := firstBodySection(msg); raw == nil {
			slog.Warn("message had no body section", "uid", msg.UID)
		} else {
			select {
			case l.out <- RawEmail{UID: msg.UID, Raw: raw}:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		l.lastUID = msg.UID
		if err := l.state.SaveIMAPState(l.uidValidity, uint32(l.lastUID)); err != nil {
			return fmt.Errorf("save imap state: %w", err)
		}
	}
	return nil
}

func firstBodySection(msg *imapclient.FetchMessageBuffer) []byte {
	for _, section := range msg.BodySection {
		if len(section.Bytes) > 0 {
			return section.Bytes
		}
	}
	return nil
}

// idle blocks until new mail arrives, the refresh interval passes, or ctx
// is cancelled. It always terminates the IDLE command cleanly so the
// connection stays usable.
func (l *Listener) idle(ctx context.Context, client *imapclient.Client) error {
	idleCmd, err := client.Idle()
	if err != nil {
		return fmt.Errorf("start idle: %w", err)
	}

	timer := time.NewTimer(idleRefresh)
	defer timer.Stop()

	var cause error
	select {
	case <-ctx.Done():
		cause = ctx.Err()
	case <-l.newMail:
	case <-timer.C:
	}

	if err := idleCmd.Close(); err != nil {
		return fmt.Errorf("stop idle: %w", err)
	}
	if err := idleCmd.Wait(); err != nil {
		return fmt.Errorf("idle: %w", err)
	}
	return cause
}
