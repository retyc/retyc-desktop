package transfer

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/service"
)

// linkTimeout bounds the new request for the link of a transfer already sent.
const linkTimeout = 15 * time.Second

// Result is a transfer sent. The link and the passphrase are secrets: they
// are for the screen and the clipboard, never for the logs.
type Result struct {
	// Link is "" when the API did not give it: the transfer is sent, and
	// listed in the web application.
	Link string
	// Passphrase is "" when only the recipients can open the transfer.
	Passphrase string
	// Recipients is how many people the transfer is addressed to.
	Recipients int
}

// source is a file of the transfer under its name there.
type source struct {
	file

	name string
	// open is the path given to the core (hold).
	open string
}

// failed is a Failure as an error of the send. Its text is the problem only.
type failed struct{ Failure }

func (f *failed) Error() string { return "transfer: " + string(f.Problem) }

func fail(f Failure) error { return &failed{f} }

// send sends sources. total receives the size of the files as they are now,
// then progress the bytes sent since its last call. own returns the address of
// the user. It returns a *failed, or
// the error of ctx.
func send(
	ctx context.Context, client *api.Client, own func() (string, error), sources []source, r request,
	total func(int64), progress func(int),
) (*Result, error) {
	size, release, failure := hold(sources)
	if failure != nil {
		return nil, fail(*failure)
	}
	defer release()
	total(size)
	generate, others, err := prepare(ctx, client, own, size, r)
	if err != nil {
		return nil, sendError(ctx, err, sources)
	}
	p := service.SendTransferParams{
		Title: r.title, Message: r.message, ExpireSecs: r.expiration, ToEmails: others,
		Sources: make([]service.TransferSource, len(sources)),
	}
	for i, src := range sources {
		p.Sources[i] = service.TransferSource{Path: src.open, Name: src.name}
	}
	if generate {
		if p.Passphrase, err = service.GenerateTransferPassphrase(); err != nil {
			return nil, sendError(ctx, err, sources)
		}
	}
	onChunk := func(_ string, n int, _ int64) { progress(n) }
	res, err := service.SendTransfer(ctx, nil, client, p, nil, onChunk)
	if !generate && api.ErrorCode(err) == api.CodePassphraseRequired {
		// A recipient has no key; nothing was created.
		if p.Passphrase, err = service.GenerateTransferPassphrase(); err != nil {
			return nil, sendError(ctx, err, sources)
		}
		res, err = service.SendTransfer(ctx, nil, client, p, nil, onChunk)
	}
	if err != nil {
		return nil, sendError(ctx, err, sources)
	}
	link := res.WebURL
	if link == "" {
		link = fetchLink(ctx, client, res.ID)
	}

	return &Result{Link: link, Passphrase: res.Passphrase, Recipients: len(others)}, nil
}

// prepare makes the checks that need the API, and returns whether the
// transfer needs a passphrase at once (nobody but the sender could open it
// otherwise) and its recipients without the sender, whom the API skips.
func prepare(
	ctx context.Context, client *api.Client, own func() (string, error), size int64, r request,
) (generate bool, others []string, err error) {
	limits, err := fetchLimits(ctx, client)
	if err != nil {
		return false, nil, err
	}
	if f := limits.check(size); f != nil {
		return false, nil, fail(*f)
	}
	if !limits.allows(r.expiration) {
		return false, nil, fail(Failure{Problem: ProblemExpiration})
	}
	key, err := client.GetActiveKey(ctx)
	if err != nil {
		return false, nil, err
	}
	if key == nil {
		return false, nil, fail(Failure{Problem: ProblemNoKey})
	}
	if len(r.recipients) > 0 {
		own, err := own()
		if err != nil {
			return false, nil, err
		}
		others = slices.DeleteFunc(slices.Clone(r.recipients), func(a string) bool { return strings.EqualFold(a, own) })
	}

	return len(others) == 0, others, nil
}

// ownAddress returns the address of the user, and keeps the one it asked for,
// unless the login account ended meanwhile.
func (m *Manager) ownAddress(ctx context.Context, s Session, client *api.Client, account int) (string, error) {
	if own := s.Account(); own != "" {
		return own, nil
	}
	m.mu.Lock()
	own := m.own
	if m.account != account {
		own = ""
	}
	m.mu.Unlock()
	if own != "" {
		return own, nil
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return "", err
	}

	m.mu.Lock()
	if m.account == account {
		m.own = me.Email
	}
	m.mu.Unlock()

	return me.Email, nil
}

// sendError turns err into a *failed, or into the error of ctx when it ended.
func sendError(ctx context.Context, err error, sources []source) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if f, ok := errors.AsType[*failed](err); ok {
		return f
	}
	f := Failure{Problem: classify(err)}
	switch f.Problem {
	case ProblemFile:
		if pe, ok := errors.AsType[*fs.PathError](err); ok {
			i := slices.IndexFunc(sources, func(s source) bool { return s.open == pe.Path })
			if i >= 0 {
				f.Name = sources[i].name
			}
		}
	case ProblemInternal:
		// The core has no type for a file that grew or shrank meanwhile.
		if name := changed(sources); name != "" {
			f = Failure{Problem: ProblemFileChanged, Name: name}
		}
	default:
	}

	return fail(f)
}

// changed returns the name of the first file that changed since hold, ""
// when none did.
func changed(sources []source) string {
	for _, s := range sources {
		info, err := os.Stat(s.path)
		if err != nil || info.Size() != s.size || !info.ModTime().Equal(s.mod) {
			return s.name
		}
	}

	return ""
}

// fetchLink asks again for the link of a transfer sent, even when ctx was
// cancelled as the transfer completed. "" when the API does not give it.
func fetchLink(ctx context.Context, client *api.Client, id string) string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), linkTimeout)
	defer cancel()
	details, err := client.GetTransferDetails(ctx, id)
	if err != nil {
		return ""
	}

	return details.WebURL
}
