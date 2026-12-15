package excellent_test

import (
	"strings"
	"testing"

	"github.com/nyaruka/goflow/excellent"
	"github.com/stretchr/testify/assert"
)

type scannedToken struct {
	tokenType excellent.XTokenType
	value     string
}

func TestScanner(t *testing.T) {
	tests := []struct {
		input  string
		tokens []scannedToken
	}{
		{`@contact`, []scannedToken{{excellent.IDENTIFIER, "contact"}}},
		{`Hi @contact how are you?`, []scannedToken{{excellent.BODY, "Hi "}, {excellent.IDENTIFIER, "contact"}, {excellent.BODY, " how are you?"}}},
		{`@contact...?`, []scannedToken{{excellent.IDENTIFIER, "contact"}, {excellent.BODY, "...?"}}},
		{`My Twitter is @bob`, []scannedToken{{excellent.BODY, "My Twitter is "}, {excellent.BODY, "@bob"}}},
		{`@(upper("abc"))`, []scannedToken{{excellent.EXPRESSION_PARENTHESES, `upper("abc")`}}},
		{` @(upper("abc")) `, []scannedToken{{excellent.BODY, " "}, {excellent.EXPRESSION_PARENTHESES, `upper("abc")`}, {excellent.BODY, " "}}},
		{`@(`, []scannedToken{{excellent.BODY, `@(`}}},
		{`@(")`, []scannedToken{{excellent.BODY, `@(")`}}},
		{`@(")")`, []scannedToken{{excellent.EXPRESSION_PARENTHESES, `")"`}}},
		{`@("zz\"zz")`, []scannedToken{{excellent.EXPRESSION_PARENTHESES, `"zz\"zz"`}}},
		{`@("\\")`, []scannedToken{{excellent.EXPRESSION_PARENTHESES, `"\\"`}}},
		{`@("a\\") b`, []scannedToken{{excellent.EXPRESSION_PARENTHESES, `"a\\"`}, {excellent.BODY, " b"}}},
		{`@("\\\"")`, []scannedToken{{excellent.EXPRESSION_PARENTHESES, `"\\\""`}}},
		{`@("\\\")`, []scannedToken{{excellent.BODY, `@("\\\")`}}},
		{`{{upper("abc")}}`, []scannedToken{{excellent.EXPRESSION_BRACES, `upper("abc")`}}},
		{`Hi {{ contact }}!`, []scannedToken{{excellent.BODY, "Hi "}, {excellent.EXPRESSION_BRACES, " contact "}, {excellent.BODY, "!"}}},
		{`{{(((1)))}}`, []scannedToken{{excellent.EXPRESSION_BRACES, `(((1)))`}}},
		{`{{"}}"}}`, []scannedToken{{excellent.EXPRESSION_BRACES, `"}}"`}}},
		{`{{"zz\"}}"}}`, []scannedToken{{excellent.EXPRESSION_BRACES, `"zz\"}}"`}}},
		{`{{"\\"}} b`, []scannedToken{{excellent.EXPRESSION_BRACES, `"\\"`}, {excellent.BODY, " b"}}},
		{`{{x}}}`, []scannedToken{{excellent.EXPRESSION_BRACES, `x`}, {excellent.BODY, "}"}}},
		{`{{a}b}}`, []scannedToken{{excellent.EXPRESSION_BRACES, `a}b`}}},
		{`{{`, []scannedToken{{excellent.BODY, `{{`}}},
		{`{{"}}`, []scannedToken{{excellent.BODY, `{{"}}`}}},
		{`{x} {`, []scannedToken{{excellent.BODY, `{x} {`}}},
		{`a{{b}}c{{d}}`, []scannedToken{{excellent.BODY, "a"}, {excellent.EXPRESSION_BRACES, "b"}, {excellent.BODY, "c"}, {excellent.EXPRESSION_BRACES, "d"}}},
		{`@contact{{x}}@(y)`, []scannedToken{{excellent.IDENTIFIER, "contact"}, {excellent.EXPRESSION_BRACES, "x"}, {excellent.EXPRESSION_PARENTHESES, "y"}}},
		{`\{{x}}`, []scannedToken{{excellent.BODY, `{{x}}`}}},
		{`a \{{x}} {{y}}`, []scannedToken{{excellent.BODY, `a {{x}} `}, {excellent.EXPRESSION_BRACES, "y"}}},
		{`\\{{x}}`, []scannedToken{{excellent.BODY, `\`}, {excellent.EXPRESSION_BRACES, "x"}}},
		{`\{x} \\x \`, []scannedToken{{excellent.BODY, `\{x} \\x \`}}},
		{`@{{x}}`, []scannedToken{{excellent.BODY, `@`}, {excellent.EXPRESSION_BRACES, "x"}}},
		{`a@\{{x}}`, []scannedToken{{excellent.BODY, `a@{{x}}`}}},
		{`a@\\{{x}}`, []scannedToken{{excellent.BODY, `a@\`}, {excellent.EXPRESSION_BRACES, "x"}}},
	}

	for _, test := range tests {
		scanner := excellent.NewXScanner(strings.NewReader(test.input), []string{"contact", "flow"})

		tokens := make([]scannedToken, 0)
		for tokenType, value := scanner.Scan(); tokenType != excellent.EOF; tokenType, value = scanner.Scan() {
			tokens = append(tokens, scannedToken{tokenType, value})
		}

		assert.Equal(t, test.tokens, tokens, "scan failed for input %s", test.input)
	}
}

func TestScannerWithoutBraces(t *testing.T) {
	scanner := excellent.NewXScanner(strings.NewReader(`{{x}} \{{y}} @(z)`), nil)
	scanner.SetBraces(false)

	tokens := make([]scannedToken, 0)
	for tokenType, value := scanner.Scan(); tokenType != excellent.EOF; tokenType, value = scanner.Scan() {
		tokens = append(tokens, scannedToken{tokenType, value})
	}

	assert.Equal(t, []scannedToken{{excellent.BODY, `{{x}} \{{y}} `}, {excellent.EXPRESSION_PARENTHESES, "z"}}, tokens)
}

func TestScannerWithoutUnescaping(t *testing.T) {
	tests := []struct {
		input  string
		tokens []scannedToken
	}{
		{`@@x`, []scannedToken{{excellent.BODY, "@@x"}}},
		{`\{{x}}`, []scannedToken{{excellent.BODY, `\{{x}}`}}},
		{`\\{{x}}`, []scannedToken{{excellent.BODY, `\\`}, {excellent.EXPRESSION_BRACES, "x"}}},
	}

	for _, test := range tests {
		scanner := excellent.NewXScanner(strings.NewReader(test.input), nil)
		scanner.SetUnescapeBody(false)

		tokens := make([]scannedToken, 0)
		for tokenType, value := scanner.Scan(); tokenType != excellent.EOF; tokenType, value = scanner.Scan() {
			tokens = append(tokens, scannedToken{tokenType, value})
		}

		assert.Equal(t, test.tokens, tokens, "scan failed for input %s", test.input)
	}
}

func TestMightHaveExpressions(t *testing.T) {
	tests := []struct {
		template string
		expected bool
	}{
		{"", false},
		{"hi there", false},
		{"  yes  ", false},
		{`C:\dir\file { } \{ }} \`, false},
		{"bob@gmail", true}, // only a scan with the context's top levels can tell it's not an identifier
		{"@@", true},
		{"@contact", true},
		{"hi @(1 + 2)", true},
		{"{{1 + 2}}", true},
		{`\{{x}}`, true},
		{"{{", true},
		{"a\x00b", true},
		{"a\xffb", true},
	}
	for _, test := range tests {
		assert.Equal(t, test.expected, excellent.MightHaveExpressions(test.template), "mismatch for %q", test.template)

		if !test.expected {
			assertScansAsItself(t, test.template)
		}
	}

	for _, src := range templateTestCases {
		if !excellent.MightHaveExpressions(src) {
			assertScansAsItself(t, src)
		}
	}
}

func FuzzMightHaveExpressions(f *testing.F) {
	for _, src := range templateTestCases {
		f.Add(src)
	}

	f.Fuzz(func(t *testing.T, src string) {
		if !excellent.MightHaveExpressions(src) {
			assertScansAsItself(t, src)
		}
	})
}

// asserts the guarantee that the scanner gives back the template unchanged, whatever its settings
func assertScansAsItself(t *testing.T, template string) {
	t.Helper()

	for _, braces := range []bool{true, false} {
		for _, unescape := range []bool{true, false} {
			scanner := excellent.NewXScanner(strings.NewReader(template), nil)
			scanner.SetBraces(braces)
			scanner.SetUnescapeBody(unescape)

			var scanned strings.Builder
			for tokenType, value := scanner.Scan(); tokenType != excellent.EOF; tokenType, value = scanner.Scan() {
				assert.Equal(t, excellent.BODY, tokenType, "unexpected token type for %q", template)
				scanned.WriteString(value)
			}

			assert.Equal(t, template, scanned.String(), "scan changed %q (braces=%v, unescape=%v)", template, braces, unescape)
		}
	}
}
