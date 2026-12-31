// Package lang gives the texts of the agent in the language of the system:
// French when it is French, English otherwise. There is no setting.
//
// A text is written once in each language, side by side, so that one without
// its translation does not compile. French comes first. The language is chosen
// when the text is used: a package variable holds a Text, never what Say
// returns, for the language is not known yet when it is initialized.
package lang

import (
	"strconv"
	"strings"
	"sync/atomic"
)

// Language is a language of the interface.
type Language int32

// The languages. English is the one before Set.
const (
	English Language = iota
	French
)

var current atomic.Int32

// Set chooses the language of the texts, once at startup (System).
func Set(l Language) { current.Store(int32(l)) }

// Current returns the language of the texts.
func Current() Language { return Language(current.Load()) }

// Tag returns the language as HTML names it.
func (l Language) Tag() string {
	if l == French {
		return "fr"
	}

	return "en"
}

// Text is a text in both languages.
type Text struct{ fr, en string }

// T returns the text fr, en in English.
func T(fr, en string) Text { return Text{fr: fr, en: en} }

// String returns the text in the current language.
func (t Text) String() string { return Say(t.fr, t.en) }

// Say returns fr or en, after the current language.
func Say(fr, en string) string {
	if Current() == French {
		return fr
	}

	return en
}

// Noun is what a number counts, singular and plural.
type Noun struct{ one, many Text }

// N returns the noun of these forms.
func N(frOne, frMany, enOne, enMany string) Noun {
	return Noun{one: T(frOne, enOne), many: T(frMany, enMany)}
}

// Count returns n and the noun: 0 is singular in French, plural in English.
func (n Noun) Count(i int) string {
	form := n.many
	if i == 1 || i == 0 && Current() == French {
		form = n.one
	}

	return strconv.Itoa(i) + " " + form.String()
}

// System returns the language of the interface for the system. Without an
// answer from it, English.
func System() Language { return first(preferred()) }

// first returns the language of the interface for the languages the user
// prefers, best first, as BCP 47 tags or as POSIX locales: only the first one
// counts.
func first(preferred []string) Language {
	if len(preferred) == 0 {
		return English
	}
	tag := strings.ToLower(strings.TrimSpace(preferred[0]))
	if i := strings.IndexAny(tag, "-_.@"); i >= 0 {
		tag = tag[:i]
	}
	if tag == "fr" {
		return French
	}

	return English
}
