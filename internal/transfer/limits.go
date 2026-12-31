package transfer

import (
	"context"
	"net/mail"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/retyc/retyc-cli/core/api"
)

// The limits of the API that no route tells.
const (
	// MaxRecipients is the limit of the web application.
	MaxRecipients = 5
	// MaxTitle is in characters.
	MaxTitle = 80
	// MinExpiration is in seconds; 0 stands for no expiration.
	MinExpiration = 1800
	// DefaultExpiration is one day, as in the web application.
	DefaultExpiration = 86400
)

// expirations are the choices of the web application, in seconds.
var expirations = []int{
	3600, 43200, DefaultExpiration, 259200, 604800, 2592000, 7776000, 15552000, 31536000, 0,
}

// Limits are what the plan of the user allows (GET /user/capabilities/upload).
type Limits struct {
	MaxSize int64 `json:"max_share_size"`
	// MaxExpiration is in seconds; nil and 0 stand for no limit.
	MaxExpiration *int `json:"max_share_expiration_time"`
	CanSend       bool `json:"feature_create_share"`
}

func fetchLimits(ctx context.Context, client *api.Client) (Limits, error) {
	var l Limits
	err := client.Get(ctx, "/user/capabilities/upload", &l)

	return l, err
}

// check returns what in the limits refuses a transfer of size bytes.
func (l Limits) check(size int64) *Failure {
	switch {
	case !l.CanSend:
		return &Failure{Problem: ProblemNotInPlan}
	case size > l.MaxSize:
		return &Failure{Problem: ProblemTooLarge, Max: l.MaxSize}
	}

	return nil
}

// allows reports whether a transfer may expire after secs seconds.
func (l Limits) allows(secs int) bool {
	if l.MaxExpiration == nil || *l.MaxExpiration == 0 {
		return true
	}

	return secs != 0 && secs <= *l.MaxExpiration
}

// Expirations returns the expirations to choose from, in seconds, under the
// limits; l is nil while they are unknown.
func Expirations(l *Limits) []int {
	if l == nil {
		return slices.Clone(expirations)
	}
	var out []int
	for _, secs := range expirations {
		if l.allows(secs) {
			out = append(out, secs)
		}
	}
	if len(out) == 0 {
		// A plan under the shortest choice: its own limit.
		out = []int{max(*l.MaxExpiration, MinExpiration)}
	}

	return out
}

// PickExpiration returns preferred when choices has it, the longest choice
// otherwise.
func PickExpiration(preferred int, choices []int) int {
	if len(choices) == 0 || slices.Contains(choices, preferred) {
		return preferred
	}

	return slices.Max(choices)
}

// parseRecipients reads addresses separated by commas, semicolons or blanks,
// in lower case (as the API compares them) and without duplicates. The second
// result is the first one that is not an address, "" when all are.
func parseRecipients(text string) (addrs []string, invalid string) {
	for _, raw := range strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\u00a0'
	}) {
		a, err := mail.ParseAddress(raw)
		if err != nil || a.Address != raw || !strings.Contains(raw[strings.LastIndexByte(raw, '@')+1:], ".") {
			return nil, raw
		}
		if addr := strings.ToLower(raw); !slices.Contains(addrs, addr) {
			addrs = append(addrs, addr)
		}
	}

	return addrs, ""
}

// Form is what the user fills in for a transfer.
type Form struct {
	// Recipients are addresses separated by commas, semicolons or blanks.
	Recipients string `json:"recipients"`
	Title      string `json:"title"`
	Message    string `json:"message"`
	// Expiration is in seconds, 0 for none.
	Expiration int `json:"expiration"`
}

// request is a Form once checked.
type request struct {
	recipients []string
	title      string
	message    string
	expiration int
}

// check reads the form; the failure names the field to correct.
func (f Form) check() (request, *Failure) {
	r := request{
		title: strings.TrimSpace(f.Title), message: strings.TrimSpace(f.Message), expiration: f.Expiration,
	}
	addrs, invalid := parseRecipients(f.Recipients)
	switch {
	case invalid != "":
		return r, &Failure{Problem: ProblemRecipient, Name: invalid}
	case len(addrs) > MaxRecipients:
		return r, &Failure{Problem: ProblemTooManyRecipients, Max: MaxRecipients}
	case utf8.RuneCountInString(r.title) > MaxTitle:
		return r, &Failure{Problem: ProblemTitle, Max: MaxTitle}
	case r.expiration != 0 && r.expiration < MinExpiration:
		return r, &Failure{Problem: ProblemExpiration}
	}
	r.recipients = addrs

	return r, nil
}
