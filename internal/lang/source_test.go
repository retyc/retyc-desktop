package lang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const root = "../.."

// french is what gives away a text in French: its letters, its quotation marks
// and its small words. Words English has too are left out.
var french = regexp.MustCompile(`(?i)[àâçéèêëîïôûùœæ«»]|(?:^|[^\pL])(?:[ldnscj]'\pL|(?:le|la|les|des|du|un|une|est|` +
	`sont|pas|vous|votre|vos|pour|dans|sur|avec|par|ou|et|ne|aux|fichiers?|dossiers?|lecteur|poste|annuler|quitter|` +
	`fermer|copier|coller|couper|ouvrir|envoyer|envoi|retour|masquer|retirer|enregistrer|terminer|titre|lien|` +
	`destinataires?|heures?|jours?|octets?|actif|avancé|plus tard)(?:$|[^\pL]))`)

// allowed are the literals in French out of a text of this package.
var allowed = map[string]bool{
	// dateText, for French only.
	"janvier": true, "février": true, "août": true, "décembre": true, " à ": true, "1er": true,
	"AUX": true, // a device of Windows
	// The accented letters a search of members ignores.
	"àáâãäåāăą": true, "çćĉċč": true, "èéêëēĕėęě": true, "ìíîïĩīĭįı": true, "òóôõöøōŏő": true,
	"ùúûüũūŭůűų": true, "æ": true, "œ": true,
	// The arguments of UnsentNotice's own count, with their English beside.
	"n'a pas pu être envoyé.": true, "n'ont pas pu être envoyés.": true,
	"n'a pu être ni envoyé, ni copié.": true, "n'ont pu être ni envoyés, ni copiés.": true,
	"n'a pu être ni envoyé, ni gardé.": true, "n'ont pu être ni envoyés, ni gardés.": true,
	"n'a pas pu être redimensionné.": true, "n'ont pas pu être redimensionnés.": true,
}

// same are the texts that are rightly the same in both languages.
var same = map[string]bool{"Cache": true, "Expiration": true, "minute": true, "minutes": true}

// TestSourceTexts reads the source of the agent, of every platform: each text
// is given in both languages, none is empty, in the wrong place or left as it
// is in French, and no French is left out of them.
func TestSourceTexts(t *testing.T) {
	texts := 0
	for _, path := range sources(t, ".go") {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		inText := map[*ast.BasicLit]bool{}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !isText(call) {
				return true
			}
			texts++
			half := len(call.Args) / 2
			given := make([]string, len(call.Args))
			for i, arg := range call.Args {
				text := literals(arg, inText)
				given[i] = text
				switch {
				case strings.TrimSpace(text) == "":
					t.Errorf("%s: an empty text", path)
				case i >= half && french.MatchString(text):
					t.Errorf("%s: French in the English %q", path, text)
				case i >= half && text == given[i-half] && !same[text]:
					t.Errorf("%s: %q is the same in both languages: is it translated?", path, text)
				}
			}

			return true
		})
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || inText[lit] {
				return true
			}
			if s, _ := strconv.Unquote(lit.Value); french.MatchString(s) && !allowed[s] {
				t.Errorf("%s: %q is in French only", path, s)
			}

			return true
		})
	}
	if texts < 300 {
		t.Errorf("only %d texts found: does the test still read the source?", texts)
	}
}

// TestPageHasNoText: the texts of the page come from Go.
func TestPageHasNoText(t *testing.T) {
	comment := regexp.MustCompile(`(?m)//.*$|<!--(?s:.*?)-->`)
	for _, ext := range []string{".js", ".html"} {
		for _, path := range sources(t, ext) {
			b, err := os.ReadFile(path) //nolint:gosec // G304: a file of the repository
			if err != nil {
				t.Fatal(err)
			}
			if found := french.FindString(comment.ReplaceAllString(string(b), "")); found != "" {
				t.Errorf("%s: French, %q", path, found)
			}
		}
	}
}

// isText reports whether call is T, N or Say of this package.
func isText(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)

	return ok && pkg.Name == "lang" && (sel.Sel.Name == "T" || sel.Sel.Name == "N" || sel.Sel.Name == "Say")
}

// literals returns the strings of arg, and adds them to seen.
func literals(arg ast.Expr, seen map[*ast.BasicLit]bool) string {
	var text strings.Builder
	ast.Inspect(arg, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			seen[lit] = true
			s, _ := strconv.Unquote(lit.Value)
			text.WriteString(s)
		}

		return true
	})

	return text.String()
}

// sources returns the files of the agent with the extension ext, the tests, the
// tools and this package left out.
func sources(t *testing.T, ext string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(root, "*"+ext))
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(path) == ext && filepath.Base(filepath.Dir(path)) != "lang" {
			paths = append(paths, path)
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	kept := paths[:0]
	for _, path := range paths {
		if !strings.HasSuffix(path, "_test.go") {
			kept = append(kept, path)
		}
	}
	if len(kept) == 0 {
		t.Fatalf("no %s file", ext)
	}

	return kept
}
