package transfer

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/retyc/retyc-cli/core/api"
	coreui "github.com/retyc/retyc-cli/core/ui"
)

const (
	// membersPage is the largest page of the API.
	membersPage = 100
	// membersTimeout bounds one request for the members.
	membersTimeout = 30 * time.Second
	// codeNoOrganization is the refusal for a user without an organization.
	codeNoOrganization = "NO_ORGANIZATION"
)

// Member is a person of the organization who can receive a transfer.
type Member struct {
	Address string `json:"address"`
	// Name is chosen by its owner; "" when there is none.
	Name string `json:"name"`
	// NoKey: the member needs a passphrase to open a transfer.
	NoKey bool `json:"noKey"`
}

// Found is the answer to a search of members.
type Found struct {
	Members []Member
	// Whole: every member is known here, a search costs no request.
	Whole bool
	// More: the server has others, not in Members.
	More bool
	// Address: the search is an address by itself, whoever it finds.
	Address bool
	// Problem is why the members could not be read, "" when they could.
	Problem Problem
}

// directory is what is known of the members of the organization: all of them,
// or the first ones of a large one.
type directory struct {
	members []Member
	whole   bool
}

// directoryLoad is a request for the directory.
type directoryLoad struct {
	done chan struct{}
	// problem is set before done is closed.
	problem Problem
}

// fetchMembers asks for the members that search finds, "" for all, but the user.
func (m *Manager) fetchMembers(ctx context.Context, s Session, account int, search string) (*directory, error) {
	client := s.TransferClient()
	own, err := m.ownAddress(ctx, s, client, account)
	if err != nil {
		return nil, err
	}
	query := url.Values{
		"size":                     {strconv.Itoa(membersPage)},
		"exclude_service_accounts": {"true"}, "exclude_machine_accounts": {"true"},
	}
	if search != "" {
		query.Set("search", search)
	}
	var page struct {
		Items []struct {
			Email    string  `json:"email"`
			FullName *string `json:"full_name"`
			Status   string  `json:"status"`
			Keys     []struct {
				Revoked bool `json:"revoked"`
			} `json:"keys"`
		} `json:"items"`
		Total int `json:"total"`
	}
	err = client.Get(ctx, "/organization/members?"+query.Encode(), &page)
	if api.ErrorCode(err) == codeNoOrganization {
		return &directory{whole: true}, nil
	}
	if err != nil {
		return nil, err
	}
	d := &directory{whole: page.Total <= len(page.Items)}
	for _, it := range page.Items {
		// An address that no form would take is not one to offer.
		if it.Status != "active" || strings.EqualFold(it.Email, own) || !isAddress(it.Email) {
			continue
		}
		person := Member{Address: strings.ToLower(it.Email), NoKey: true}
		if it.FullName != nil {
			person.Name = strings.TrimSpace(coreui.FileName(*it.FullName))
		}
		for _, k := range it.Keys {
			person.NoKey = person.NoKey && k.Revoked
		}
		d.members = append(d.members, person)
	}

	return d, nil
}

// LoadMembers asks for the members of the organization, for the screen. A
// failure keeps the ones known.
func (m *Manager) LoadMembers() { m.loadDirectory() }

// loadDirectory is LoadMembers; it returns the request made, or the one already
// running, nil without a session.
func (m *Manager) loadDirectory() *directoryLoad {
	s, account := m.session()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.directoryLoad != nil {
		return m.directoryLoad
	}
	if s == nil || m.account != account {
		return nil
	}
	load := &directoryLoad{done: make(chan struct{})}
	m.directoryLoad = load
	go func() {
		defer close(load.done)
		ctx, cancel := context.WithTimeout(context.Background(), membersTimeout)
		defer cancel()
		d, err := m.fetchMembers(ctx, s, account, "")
		if err != nil {
			load.problem = classify(err)
		}
		m.mu.Lock()
		if m.account != account {
			m.mu.Unlock()

			return
		}
		m.directoryLoad, m.directoryFailed = nil, err != nil
		if err == nil {
			m.directory = d
		}
		m.mu.Unlock()
		if err != nil {
			m.opts.Logf("transfer: the members are unavailable: %s", load.problem)
		} else {
			m.opts.Logf("transfer: %d members to choose from (all: %t)", len(d.members), d.whole)
		}
		m.notify(Changed)
	}()

	return load
}

// offersMembers reports whether there are members to choose from, or may be: a
// failure is told once the user asks for them. mu is held.
func (m *Manager) offersMembers() bool {
	if m.directory == nil {
		return m.directoryFailed
	}

	return !m.directory.whole || len(m.directory.members) > 0
}

// SearchMembers returns the members whose address or name has search, "" for
// all. It waits for the server when it has to. The answer is empty when the
// session ended meanwhile: the members are not those of the next user.
func (m *Manager) SearchMembers(search string) Found {
	search = strings.Join(strings.Fields(search), " ")
	s, account := m.session()
	d, current := m.known(account)
	if s == nil {
		return Found{Problem: ProblemUnreachable}
	}
	if d == nil && current {
		load := m.loadDirectory()
		if load == nil {
			return Found{}
		}
		<-load.done
		if d, current = m.known(account); current && d == nil {
			return Found{Problem: load.problem}
		}
	}
	if !current {
		return Found{}
	}
	if d.whole || search == "" {
		return Found{Members: d.find(search), Whole: d.whole, More: !d.whole, Address: isAddress(search)}
	}
	ctx, cancel := context.WithTimeout(context.Background(), membersTimeout)
	defer cancel()
	found, err := m.fetchMembers(ctx, s, account, search)
	if _, current = m.known(account); !current {
		return Found{}
	}
	if err != nil {
		p := classify(err)
		m.opts.Logf("transfer: the search of members failed: %s", p)

		return Found{Problem: p}
	}

	return Found{Members: found.members, More: !found.whole, Address: isAddress(search)}
}

// known returns the directory, and whether account is still the login in force.
func (m *Manager) known(account int) (*directory, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.directory, m.account == account
}

// find returns the members whose address or name has search, whatever its case
// and its accents.
func (d *directory) find(search string) []Member {
	search = fold(search)
	var out []Member
	for _, m := range d.members {
		// Twice the name, for a search by the last name then the first one.
		if strings.Contains(fold(m.Address), search) || strings.Contains(fold(m.Name+" "+m.Name), search) {
			out = append(out, m)
		}
	}

	return out
}

// plain gives the letters of Latin alphabets without their accents, in lower
// case. Accents of their own (decomposed letters) are dropped by fold.
var plain = func() map[rune]string {
	letters := map[rune]string{}
	for base, accented := range map[string]string{
		"a": "àáâãäåāăą", "c": "çćĉċč", "d": "ðďđ", "e": "èéêëēĕėęě", "g": "ĝğġģ", "h": "ĥħ", "i": "ìíîïĩīĭįı",
		"j": "ĵ", "k": "ķ", "l": "ĺļľŀł", "n": "ñńņň", "o": "òóôõöøōŏő", "r": "ŕŗř", "s": "śŝşšș", "t": "ţťŧț",
		"u": "ùúûüũūŭůűų", "w": "ŵ", "y": "ýÿŷ", "z": "źżž", "ae": "æ", "oe": "œ", "ss": "ß", "th": "þ",
	} {
		for _, r := range accented {
			letters[r] = base
		}
	}

	return letters
}()

// fold returns s in lower case, without accents.
func fold(s string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(s) {
		switch base, ok := plain[r]; {
		case ok:
			out.WriteString(base)
		case !unicode.Is(unicode.Mn, r):
			out.WriteRune(r)
		}
	}

	return out.String()
}
