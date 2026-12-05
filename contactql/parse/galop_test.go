package parse

import (
	"fmt"
	"testing"

	"github.com/antlr4-go/antlr/v4"
	gen "github.com/nyaruka/goflow/antlr/gen/contactql"
)

// recordingListener records every syntax error with its position.
type recordingListener struct {
	*antlr.DefaultErrorListener
	errs []string
}

func (l *recordingListener) SyntaxError(_ antlr.Recognizer, _ any, line, column int, msg string, _ antlr.RecognitionException) {
	l.errs = append(l.errs, fmt.Sprintf("%d:%d %s", line, column, msg))
}

// parseWith parses text with the given lexer and parser constructors, returning the tree and every syntax error.
func parseWith(text string, newLexer func(antlr.CharStream) antlr.Lexer, newParser func(antlr.TokenStream) interface {
	antlr.Parser
	Parse() gen.IParseContext
}) (string, []string) {
	lexer := newLexer(antlr.NewInputStream(text))
	listener := &recordingListener{}
	lexer.RemoveErrorListeners()
	lexer.AddErrorListener(listener)
	p := newParser(antlr.NewCommonTokenStream(lexer, 0))
	p.RemoveErrorListeners()
	p.AddErrorListener(listener)
	tree := p.Parse()
	return tree.ToStringTree(nil, p), listener.errs
}

// FuzzGalopParser checks that galop's parser builds the same tree as the ANTLR parser it replaces and reports the
// same syntax errors, in the same order and at the same positions. The seeds run with go test; go test -fuzz
// explores further.
func FuzzGalopParser(f *testing.F) {
	for _, q := range []string{
		``, `will`, `"will"`, `0123456566`, `age = 35`, `age <= 18`, `tel!=12345`, `name != "Joe X"`,
		`MAILTO ~ user@example.com`, `twitter:bob_smith`, `dob < 1981/05/28`, `created_on > 20-02-2020`,
		`uuid = ba96bf7f-bc2a-4873-a7c7-254d1927c4e3`, `color=red or age>10`, `age != "" OR xyz != ""`,
		`name = "\\\"" OR name = "b"`, `(age = 1 OR (name = x AND tel ~ 5)) AND twitter:bob`, `group != "U-Reporters"`,
		`name. = "x"`, `name = "x`, `(`, `age > 10 and (`, `name ~`, `= 3`, `a = b c = d`, `$`, `age > 10)`,
	} {
		f.Add(q)
	}
	f.Fuzz(func(t *testing.T, q string) {
		antlrTree, antlrErrs := parseWith(q,
			func(c antlr.CharStream) antlr.Lexer { return gen.NewContactQLLexer(c) },
			func(s antlr.TokenStream) interface {
				antlr.Parser
				Parse() gen.IParseContext
			} {
				return gen.NewContactQLParser(s)
			})
		galopTree, galopErrs := parseWith(q,
			func(c antlr.CharStream) antlr.Lexer { return gen.NewContactQLGalopLexer(c) },
			func(s antlr.TokenStream) interface {
				antlr.Parser
				Parse() gen.IParseContext
			} {
				return gen.NewContactQLGalopParser(s)
			})
		if galopTree != antlrTree {
			t.Errorf("%q: galop's tree differs from ANTLR's:\n galop %s\n ANTLR %s", q, galopTree, antlrTree)
		}
		if fmt.Sprint(galopErrs) != fmt.Sprint(antlrErrs) {
			t.Errorf("%q: galop's errors differ from ANTLR's:\n galop %q\n ANTLR %q", q, galopErrs, antlrErrs)
		}
	})
}
