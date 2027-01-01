package transfer

import (
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Recipient is a piece of what the user typed or pasted as recipients.
type Recipient struct {
	// Address is in lower case, as the API compares them; it is the piece as
	// given when it is not Valid.
	Address string `json:"address"`
	Valid   bool   `json:"valid"`
	// Member: a known member of the organization. Name is the one of the member:
	// never the one given with the address, which anybody can choose.
	Member bool   `json:"member"`
	Name   string `json:"name"`
	// NoKey: the member has no key, and needs a passphrase.
	NoKey bool `json:"noKey"`
	// Self: the account of the user, whom the API skips.
	Self bool `json:"self"`
}

// The bounds of a text of recipients, far over what MaxRecipients allows: past
// them, it is something else, pasted by mistake.
const (
	maxRecipientsText = 16 << 10 // in bytes
	maxPieces         = 100
)

// ParseRecipients reads recipients as the user types them or as mail clients
// copy them: addresses separated by commas, semicolons or blanks, and
// `Name <address>`, whose name is dropped. They come in order, without
// duplicates, with what is not an address. ok is false for a text over the
// bounds, of which nothing is read.
func ParseRecipients(text string) (found []Recipient, ok bool) {
	if len(text) > maxRecipientsText {
		return nil, false
	}
	known := map[string]bool{}
	add := func(pieces ...string) {
		for _, raw := range pieces {
			raw = strings.TrimFunc(raw, isWrapping)
			r := Recipient{Address: raw}
			if isAddress(raw) {
				r = Recipient{Address: strings.ToLower(raw), Valid: true}
			}
			if raw != "" && raw != "," && !known[r.Address] {
				known[r.Address] = true
				found = append(found, r)
			}
		}
	}
	// words are the ones read since the last address or semicolon, commas
	// included: the last ones may be the name of the next address.
	var words []string
	for text != "" {
		r, size := utf8.DecodeRuneInString(text)
		switch {
		case angleEnd(text) > 0:
			size = angleEnd(text)
			add(words[:nameStart(words)]...)
			add(text[1 : size-1])
			words = words[:0]
		case r == ';' || r == '\n' || r == '\r':
			add(words...)
			words = words[:0]
		case r == ',':
			words = append(words, ",")
		case !unicode.IsSpace(r):
			size = wordEnd(text)
			words = append(words, text[:size])
		}
		text = text[size:]
	}
	add(words...)

	return found, len(found) <= maxPieces
}

// nameStart returns where the name of an address starts in the words before it.
// It holds no "@" nor angle bracket, and one comma at most, as in "Dupont, Jean <address>"; a quoted
// one is a single word, which may hold anything.
func nameStart(words []string) int {
	start := len(words)
	if start == 0 || words[start-1] == "," {
		return start
	}
	if last := words[start-1]; quotedEnd(last) == len(last) {
		return start - 1
	}
	for commas := 0; start > 0 && !strings.ContainsAny(words[start-1], "@<>"); start-- {
		if words[start-1] == "," {
			if commas++; commas > 1 {
				break
			}
		}
	}

	return start
}

// angleEnd returns the end of the "<…>" text starts with, 0 when it does not, or
// when it is blank.
func angleEnd(text string) int {
	if text[0] != '<' {
		return 0
	}
	i := strings.IndexAny(text[1:], "<>\n\r")
	if i < 0 || text[1+i] != '>' || strings.TrimSpace(text[1:1+i]) == "" {
		return 0
	}

	return i + 2
}

// wordEnd returns the end of the word text starts with. What is between
// quotation marks, at its start, is a part of it whatever it holds.
func wordEnd(text string) int {
	end := quotedEnd(text)
	for i, r := range text[end:] {
		if at := end + i; unicode.IsSpace(r) || r == ',' || r == ';' || r == '<' && angleEnd(text[at:]) > 0 {
			return at
		}
	}

	return len(text)
}

// quotedEnd returns the end of the quoted string text starts with, 0 when it
// does not, or when the string does not end on its line.
func quotedEnd(text string) int {
	if text[0] != '"' {
		return 0
	}
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		case '\n', '\r':
			return 0
		}
	}

	return 0
}

// isWrapping reports whether r, around an address, is not a part of it: blanks,
// quotation marks, apostrophes and the invisible marks of a copied text.
func isWrapping(r rune) bool {
	return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`"'“”‘’`, r)
}

// isAddress reports whether raw is an e-mail address and nothing else, with a
// domain name. Out of ASCII, only letters, their accents and digits are taken: of
// anything else, the user could not see what is wrong with the address.
func isAddress(raw string) bool {
	a, err := mail.ParseAddress(raw)
	if err != nil || a.Address != raw {
		return false
	}
	at := strings.LastIndexByte(raw, '@')
	if strings.ContainsFunc(raw[:at], func(r rune) bool { return r >= utf8.RuneSelf && !isLetter(r) }) {
		return false
	}
	labels := strings.Split(raw[at+1:], ".")
	for _, label := range labels {
		if label == "" || label[0] == '-' || label[len(label)-1] == '-' ||
			strings.ContainsFunc(label, func(r rune) bool { return r != '-' && !isLetter(r) }) {
			return false
		}
	}

	return len(labels) > 1
}

// isLetter reports whether r is a letter, the accent of one or a digit, and is
// visible: some letters and accents of Unicode are not.
func isLetter(r rune) bool {
	return unicode.In(r, unicode.L, unicode.M, unicode.Nd) &&
		!unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// CheckRecipients is ParseRecipients, with what is known of the members of the
// organization.
func (m *Manager) CheckRecipients(text string) (found []Recipient, ok bool) {
	found, ok = ParseRecipients(text)
	if !ok {
		return nil, false
	}
	own := ""
	if s := m.opts.Session(); s != nil {
		own = s.Account()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if own == "" {
		own = m.own
	}
	for i := range found {
		r := &found[i]
		r.Self = r.Valid && strings.EqualFold(r.Address, own)
		if m.directory == nil || !r.Valid {
			continue
		}
		for _, known := range m.directory.members {
			if known.Address == r.Address {
				r.Member, r.Name, r.NoKey = true, known.Name, known.NoKey
			}
		}
	}

	return found, true
}
