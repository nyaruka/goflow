package excellent_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/excellent"
	"github.com/nyaruka/goflow/excellent/functions"
	"github.com/nyaruka/goflow/excellent/types"
	"github.com/nyaruka/goflow/test"
	"github.com/stretchr/testify/assert"
)

var xs = types.NewXText
var xn = types.RequireXNumberFromString
var xi = types.NewXNumberFromInt
var ERROR = types.NewXErrorf("any error")

func TestParse(t *testing.T) {
	// context callback is optional
	exp, err := excellent.Parse(`foo + 1`, nil)
	assert.NoError(t, err)
	assert.IsType(t, &excellent.BinaryOperation{}, exp)

	var paths [][]string
	exp, err = excellent.Parse(`foo.bar + 1`, func(p []string) { paths = append(paths, p) })
	assert.NoError(t, err)
	assert.IsType(t, &excellent.BinaryOperation{}, exp)
	assert.Equal(t, [][]string{{"foo"}, {"foo", "bar"}}, paths)

	// if errors occur during parsing, first is returned
	_, err = excellent.Parse(`(foo +)`, nil)
	assert.EqualError(t, err, "syntax error at )")

	// deeply nested expressions are rejected before parsing rather than overflowing the stack
	deep := strings.Repeat("(", 100000) + "1" + strings.Repeat(")", 100000)
	assert.NotPanics(t, func() {
		_, err = excellent.Parse(deep, nil)
	})
	assert.EqualError(t, err, "expression nesting too deep")
}

func TestEvaluateTemplateValue(t *testing.T) {
	array1d := types.NewXArray(types.NewXText("a"), types.NewXText("b"), types.NewXText("c"))
	array2d := types.NewXArray(array1d, types.NewXArray(types.NewXText("one"), types.NewXText("two"), types.NewXText("three")))

	ctx := types.NewXObject(map[string]types.XValue{
		"string1": types.NewXText("foo"),
		"string2": types.NewXText("bar"),
		"string3": types.NewXText("🐒"),
		"key":     types.NewXText("four"),
		"int1":    types.NewXNumberFromInt(1),
		"int2":    types.NewXNumberFromInt(2),
		"dec1":    types.RequireXNumberFromString("1.5"),
		"dec2":    types.RequireXNumberFromString("2.5"),
		"words":   types.NewXText("one two three"),
		"array1d": array1d,
		"array2d": array2d,
	})

	env := envs.NewBuilder().Build()

	evaluateTests := []struct {
		template string
		expected types.XValue
	}{
		{"hello world", xs("hello world")},
		{"@hello", xs("@hello")},
		{"@(title(\"hello\"))", xs("Hello")},
		{"{{title(\"hello\")}}", xs("Hello")},
		{" {{ dec1 + dec2 }} ", xn("4.0")},
		{"{{array2d[0]}}", array1d},

		{"@dec1", xn("1.5")},
		{"@(dec1 + dec2)", xn("4.0")},

		{"@array1d", array1d},
		{"@(array1d[0])", xs("a")},
		{"@(array1d[1])", xs("b")},
		{"@(array2d[0])", array1d},
		{"@(array2d[0][2])", xs("c")},
		{"@array1d.0", xs("a")},
		{"@array1d.1", xs("b")},
		{"@array2d.0.2", ERROR},

		{"@string1 world", xs("foo world")},
		{"@string3", xs("🐒")},
		{`@("\u00a9 \u00ae \u2764")`, xs("© ® ❤")},
		{`@("\U0001F697 \U0001F680")`, xs("🚗 🚀")},

		{"@(-10)", xi(-10)},
		{"@(-asdf)", ERROR},

		{"@(2^2)", xi(4)},
		{"@(2^asdf)", ERROR},
		{"@(asdf^2)", ERROR},

		{"@(1+2)", xi(3)},
		{"@(1-2.5)", xn("-1.5")},
		{"@(1-asdf)", ERROR},
		{"@(asdf+1)", ERROR},

		{"@(1*2)", xi(2)},
		{"@(1/2)", xn("0.5")},
		{"@(1/0)", ERROR},
		{"@(1*asdf)", ERROR},
		{"@(asdf/1)", ERROR},

		{"@(false)", types.XBooleanFalse},
		{"@(TRUE)", types.XBooleanTrue},

		{"@(1+1+1)", xi(3)},
		{"@(5-2+1)", xi(4)},
		{"@(2*3*4+2)", xi(26)},
		{"@(4*3/4)", xi(3)},
		{"@(4/2*4)", xi(8)},
		{"@(2^2^2)", xi(16)},
		{"@(\"a\" & \"b\" & \"c\")", xs("abc")},
		{"@(1+3 <= 1+4)", types.XBooleanTrue},

		// string equality
		{`@("asdf" = "asdf")`, types.XBooleanTrue},
		{`@("asdf" = "basf")`, types.XBooleanFalse},
		{`@("asdf" = "ASDF")`, types.XBooleanFalse}, // case-sensitive
		{`@("asdf" != "asdf")`, types.XBooleanFalse},
		{`@("asdf" != "basf")`, types.XBooleanTrue},

		// bool equality
		{"@(true = true)", types.XBooleanTrue},
		{"@(true = false)", types.XBooleanFalse},
		{"@(true = TRUE)", types.XBooleanTrue},

		// numerical equality
		{"@((1 = 1))", types.XBooleanTrue},
		{"@((1 != 2))", types.XBooleanTrue},
		{"@(1 = 1)", types.XBooleanTrue},
		{"@(1 = 2)", types.XBooleanFalse},
		{"@(1 != 2)", types.XBooleanTrue},
		{"@(1 != 1)", types.XBooleanFalse},
		{"@(-1 = 1)", types.XBooleanFalse},
		{"@(1.0 = 1)", types.XBooleanTrue},
		{"@(1.1 = 1.10)", types.XBooleanTrue},
		{"@(1.1234 = 1.10)", types.XBooleanFalse},
		{`@(1 = number("1.0"))`, types.XBooleanTrue},
		{"@(11=11=11)", types.XBooleanFalse}, // 11=11 -> TRUE, then TRUE != 11
		{"@(2 + 1 = 3)", types.XBooleanTrue},
		{"@(7 != 2 + 1)", types.XBooleanTrue},

		{"@(upper = UPPER)", types.XBooleanTrue},
		{"@(upper = lower)", types.XBooleanFalse},
		{"@(upper != lower)", types.XBooleanTrue},

		// date equality
		{`@(datetime("2018-04-16") = datetime("2018-04-16"))`, types.XBooleanTrue},
		{`@(datetime("2018-04-16") != datetime("2018-04-16"))`, types.XBooleanFalse},
		{`@(datetime("2018-04-16") = datetime("2017-03-20"))`, types.XBooleanFalse},
		{`@(datetime("2018-04-16") != datetime("2017-03-20"))`, types.XBooleanTrue},
		{`@(datetime("xxx") = datetime("2017-03-20"))`, ERROR},

		// other comparisons must be numerical
		{"@(2 > 1)", types.XBooleanTrue},
		{"@(1 > 2)", types.XBooleanFalse},
		{"@(2 >= 1)", types.XBooleanTrue},
		{"@(1 >= 2)", types.XBooleanFalse},
		{"@(1 <= 2)", types.XBooleanTrue},
		{"@(2 <= 1)", types.XBooleanFalse},
		{"@(1 < 2)", types.XBooleanTrue},
		{"@(2 < 1)", types.XBooleanFalse},
		{`@(1 < "asdf")`, ERROR}, // can't use with strings
		{`@("asdf" < "basf")`, ERROR},
		{"@(1<2<3)", ERROR}, // can't chain

		// nulls
		{"@(null)", nil},
		{"@(NULL)", nil},
		{"@(null = NULL)", types.XBooleanTrue},
		{"@(null != NULL)", types.XBooleanFalse},

		{"@(\"foo\" & \"bar\")", xs("foobar")},
		{"@(missing & \"bar\")", ERROR},
		{"@(\"foo\" & missing)", ERROR},

		{"@(TITLE(string1))", xs("Foo")},
		{"@(MISSING(string1))", ERROR},          // non-existent function
		{"@(TITLE(string1, string2))", ERROR},   // wrong number of args
		{"@(TITLE)", functions.Lookup("title")}, // functions are values too

		{`@(text((x) => "abc"))`, xs("<anon>")},
		{`@(((x, y) => x + y)(1, 2))`, xi(3)},
		{`@(((x) => x & int1)("a"))`, xs("a1")},          // anon function sees parent scope context
		{`@(((x) => upper(x))("abc"))`, xs("ABC")},       // including functions in root scope
		{`@(((upper) => upper & upper)("a"))`, xs("aa")}, // and can even shadow them
		{`@(((x, y) => "abc")(1))`, ERROR},               // wrong number of args

		{"@(1 = asdf)", ERROR},       // asdf isn't a valid context item
		{"@(asdf = 1)", ERROR},       // asdf isn't a valid context item
		{"@((1 / 0).field)", ERROR},  // can't resolve a property on an error value
		{"@((1 / 0)[0])", ERROR},     // can't index into an error value
		{"@(array1d[1 / 0])", ERROR}, // index expression can't be an error

		{"@(split(words, \" \")[0])", xs("one")},
		{"@(split(words, \" \")[1])", xs("two")},
		{"@(split(words, \" \")[-1])", xs("three")},

		{"@string1 @string2", xs("foo bar")}, // falls back to template evaluation if necessary
	}

	for _, tc := range evaluateTests {
		eval := excellent.NewEvaluator(excellent.DefaultEvaluationBudget)
		result, _, err := eval.TemplateValue(t.Context(), env, ctx, tc.template)
		assert.NoError(t, err)

		// don't check error equality - just check that we got an error if we expected one
		if tc.expected == ERROR {
			assert.True(t, types.IsXError(result), "expecting error, got %T{%s} evaluating template '%s'", result, result, tc.template)
		} else {
			test.AssertXEqual(t, tc.expected, result, "output mismatch for template '%s'", tc.template)
		}
	}
}

func TestEvaluateTemplate(t *testing.T) {
	ctx := types.NewXObject(map[string]types.XValue{
		"string1":  types.NewXText("foo"),
		"string2":  types.NewXText("bar"),
		"_special": types.NewXText("🐒"),
		"汉字":       types.NewXText("simplified chinese"),
		"int1":     types.NewXNumberFromInt(1),
		"int2":     types.NewXNumberFromInt(2),
		"dec1":     types.RequireXNumberFromString("1.5"),
		"dec2":     types.RequireXNumberFromString("2.5"),
		"words":    types.NewXText("one two three"),
		"array1":   types.NewXArray(types.NewXText("one"), types.NewXText("two"), types.NewXText("three")),
		"thing": types.NewXObject(map[string]types.XValue{
			"foo":     types.NewXText("bar"),
			"zed":     types.NewXNumberFromInt(123),
			"missing": nil,
		}),
		"func": functions.Lookup("upper"),
		"err":  types.NewXError(fmt.Errorf("an error")),
		"object1": types.NewXObject(map[string]types.XValue{
			"__default__": types.NewXText("123"),
			"foo":         types.NewXNumberFromInt(123),
		}),
		"object2": types.NewXObject(map[string]types.XValue{
			"__default__": types.XTextEmpty,
			"foo":         types.NewXNumberFromInt(234),
		}),
	})

	evaluateAsStringTests := []struct {
		template string
		expected string
		hasError bool
	}{
		{`hello world`, "hello world", false},
		{`@("hello\nworld")`, "hello\nworld", false},
		{`@("\"hello\nworld\"")`, "\"hello\nworld\"", false},
		{`@("hello😁world")`, "hello😁world", false},
		{`@("\\")`, `\`, false},
		{`@("a\\") b`, `a\ b`, false},
		{`@(replace("a\\b", "\\", "/")) c`, "a/b c", false},
		{`@("\\\"")`, `\"`, false},
		{`@("hello\U0001F601world")`, "hello😁world", false},
		{`@(title("hello"))`, "Hello", false},
		{`@(title(hello))`, "", true},
		{`Hello @(title(string1))`, "Hello Foo", false},
		{`Hello @@string1`, "Hello @string1", false},
		{`Hello @(_special)`, "Hello 🐒", false},
		{`Hello @_special`, "Hello 🐒", false},

		// functions are values too
		{`@(Title)`, "title", false},
		{`@((title)("xyz"))`, "Xyz", false},
		{`@(func("xyz"))`, "XYZ", false},
		{`@(array(upper)[0]("hello"))`, "HELLO", false},
		{`@(object("a", lower, "b", upper).a("Hello"))`, "hello", false},

		// an identifier which isn't valid top-level is ignored completely
		{"@hello", "@hello", false},
		{"@hello.bar", "@hello.bar", false},
		{"My email is foo@bar.com", "My email is foo@bar.com", false},

		// identifier which is valid top-level, errors and isn't echo'ed back
		{"@string1.xxx", "", true},

		{"1 + 2", "1 + 2", false},
		{"@(1 + 2)", "3", false},

		{"@", "@", false},
		{"@@", "@", false},
		{"@@string1", "@string1", false},
		{"@@@string1", "@foo", false},

		{"@string1@string2", "foobar", false},
		{"@(string1 & string2)", "foobar", false},
		{"@string1.@string2", "foo.bar", false},
		{"@string1.@string2.@string3", "foo.bar.@string3", false},

		{"@(汉字)", "simplified chinese", false},
		{"@(string1", "@(string1", false},
		{"@ (string1", "@ (string1", false},
		{"@ (string1)", "@ (string1)", false},

		{"@(int1 + int2)", "3", false},
		{"@(1 + \"asdf\")", "", true},

		{"@(int1 + string1)", "", true},

		{"@(dec1 + dec2)", "4", false},

		{"@(TITLE(missing))", "", true},
		{"@(TITLE(string1.xxx))", "", true},

		{"@array1", `[one, two, three]`, false},
		{"@array1[0]", `[one, two, three][0]`, false}, // [n] notation not supported outside expression
		{"@(array1 [0])", "one", false},
		{"@(array1[0])", "one", false},
		{"@(array1[3 - 3])", "one", false},
		{"@(array1[-1])", "three", false}, // negative index
		{"@(array1.0)", "one", false},
		{"@array1.0", "one", false},

		{"@(split(words, \" \")[0])", "one", false},
		{"@(split(words, \" \")[1])", "two", false},
		{"@(split(words, \" \")[-1])", "three", false},

		{`@(thing.foo)`, "bar", false},
		{`@((thing).foo)`, "bar", false},
		{`@(thing["foo"])`, "bar", false},
		{`@(thing["FOO"])`, "bar", false}, // array notation also not case-sensitive
		{`@(thing[lower("FOO")])`, "bar", false},
		{`@(thing["f" & "o" & "o"])`, "bar", false},
		{`@(thing[string1])`, "bar", false},
		{`@(thing.zed)`, "123", false},
		{`@(thing.missing)`, "", false},    // missing is nil which becomes empty string
		{`@(thing.missing.xxx)`, "", true}, // but can't look up a property on nil
		{`@(thing.xxx)`, "", true},

		// objects with defaults
		{`@object1`, "123", false},
		{`@object2`, "", false},

		// braced expressions
		{`Hello {{title(string1)}}!`, "Hello Foo!", false},
		{`{{ string1 & string2 }}`, "foobar", false},
		{`{{replace("a\\b", "\\", "/")}} c`, "a/b c", false},
		{`{{if(int1 > 0, "}}", "{{")}}`, "}}", false},
		{`{{hello}}`, "", true}, // unlike @hello, always evaluated
		{`{{string1`, "{{string1", false},
		{`{string1}`, "{string1}", false},
		{`\{{string1}}`, "{{string1}}", false},
		{`\\{{string1}}`, `\foo`, false},
		{`a\b`, `a\b`, false},
		{`@string1{{string2}}`, "foobar", false},
		{`@{{string1}}`, "@foo", false},
		{`@\{{string1}}`, "@{{string1}}", false},
	}

	env := envs.NewBuilder().Build()
	for _, tc := range evaluateAsStringTests {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("panic evaluating template %s", tc.template)
			}
		}()

		eval := excellent.NewEvaluator(excellent.DefaultEvaluationBudget)
		val, _, err := eval.Template(t.Context(), env, ctx, tc.template, nil)

		if tc.hasError {
			assert.Error(t, err, "expected error evaluating template '%s'", tc.template)
		} else {
			assert.NoError(t, err, "unexpected error evaluating template '%s'", tc.template)
			assert.Equal(t, tc.expected, val, " output mismatch for template: '%s'", tc.template)
		}
	}
}

func TestEvaluateTemplateWithEscaping(t *testing.T) {
	ctx := types.NewXObject(map[string]types.XValue{
		"string1": types.NewXText(`""; DROP`),
	})

	escaping := func(s string) string {
		return strings.Replace(s, `"`, `\"`, -1)
	}

	eval := excellent.NewEvaluator(excellent.DefaultEvaluationBudget)
	env := envs.NewBuilder().Build()
	val, _, err := eval.Template(t.Context(), env, ctx, `Hi @string1`, escaping)
	assert.NoError(t, err)
	assert.Equal(t, `Hi \"\"; DROP`, val)
}

func TestEvaluateTemplateWithDeprecatedValues(t *testing.T) {
	dep1 := types.NewXText(`abc`)
	dep1.SetDeprecated("foooo")

	dep2 := types.NewXText(`xyz`)
	dep2.SetDeprecated("noooo")

	ctx := types.NewXObject(map[string]types.XValue{
		"foo": types.NewXObject(map[string]types.XValue{
			"bar": types.NewXText(`123`),
			"zzz": dep1,
		}),
		"yyy": dep2,
	})

	eval := excellent.NewEvaluator(excellent.DefaultEvaluationBudget)
	env := envs.NewBuilder().Build()

	val, warnings, err := eval.Template(t.Context(), env, ctx, `Hi @foo.bar`, nil)
	assert.NoError(t, err)
	assert.Equal(t, `Hi 123`, val)
	assert.Len(t, warnings, 0)

	val, warnings, err = eval.Template(t.Context(), env, ctx, `Hi @foo.zzz`, nil)
	assert.NoError(t, err)
	assert.Equal(t, `Hi abc`, val)
	assert.Equal(t, []string{"foooo"}, warnings)

	val, warnings, err = eval.Template(t.Context(), env, ctx, `Hi @yyy @foo.zzz`, nil)
	assert.NoError(t, err)
	assert.Equal(t, `Hi xyz abc`, val)
	assert.Equal(t, []string{"noooo", "foooo"}, warnings)
}

func TestEvaluationErrors(t *testing.T) {
	env := envs.NewBuilder().Build()
	ctx := types.NewXObject(map[string]types.XValue{
		"foo": types.NewXText("bar"),
	})

	tcs := []struct {
		template string
		errorMsg string
	}{
		// parser errors
		{`@('x')`, `error evaluating @('x'): syntax error at 'x'`},
		{`@(0 / )`, `error evaluating @(0 / ): syntax error at `},
		{`@(0 / )@('x')`, `error evaluating @(0 / ): syntax error at , error evaluating @('x'): syntax error at 'x'`},
		{`@(1.1.0)`, `error evaluating @(1.1.0): syntax error at .0`},
		{`@(NULL.x)`, `error evaluating @(NULL.x): syntax error at .x`},
		{`@(False.g)`, `error evaluating @(False.g): syntax error at .g`},
		{`@("abc".v)`, `error evaluating @("abc".v): syntax error at .v`},

		// lookup errors
		{`@(hello)`, `error evaluating @(hello): context has no property 'hello'`},
		{`@((1).x)`, `error evaluating @((1).x): 1 doesn't support lookups`},
		{`@((1)[0])`, `error evaluating @((1)[0]): 1 doesn't support lookups`},
		{`@((1)["x"])`, `error evaluating @((1)["x"]): 1 doesn't support lookups`},
		{`@((TRUE).x)`, `error evaluating @((TRUE).x): true doesn't support lookups`},
		{`@((TRUE)["x"])`, `error evaluating @((TRUE)["x"]): true doesn't support lookups`},
		{`@(foo.x)`, `error evaluating @(foo.x): "bar" doesn't support lookups`},
		{`@(foo["x"])`, `error evaluating @(foo["x"]): "bar" doesn't support lookups`},
		{`@foo.x`, `error evaluating @foo.x: "bar" doesn't support lookups`},
		{`@(array(1, 2)[5])`, `error evaluating @(array(1, 2)[5]): index 5 out of range for 2 items`},
		{`@(array(1, 2)["x"])`, `error evaluating @(array(1, 2)["x"]): unable to convert "x" to a number`},

		// conversion errors
		{`@(1 + null)`, `error evaluating @(1 + null): unable to convert null to a number`},
		{`@(1 + true)`, `error evaluating @(1 + true): unable to convert true to a number`},
		{`@("a" + 2)`, `error evaluating @("a" + 2): unable to convert "a" to a number`},
		{`@(format_datetime("x"))`, `error evaluating @(format_datetime("x")): error calling format_datetime(...): unable to convert "x" to a datetime`},
		{`@(format_datetime(3))`, `error evaluating @(format_datetime(3)): error calling format_datetime(...): unable to convert 3 to a datetime`},

		// number range errors
		{`@(2 ^ 400)`, `error evaluating @(2 ^ 400): number value out of range`},
		{`@(1234567890123456789012345678901234567)`, `error evaluating @(1234567890123456789012345678901234567): number 1234567890123456789012345678901234567 is out of range`},

		// function call errors
		{`@(FOO())`, `error evaluating @(FOO()): foo is not a function`},
		{`@(count(1))`, `error evaluating @(count(1)): error calling count(...): value isn't countable`},
		{`@(word_count())`, `error evaluating @(word_count()): error calling word_count(...): need 1 to 2 argument(s), got 0`},
		{`@(word_count("a", "b", "c"))`, `error evaluating @(word_count("a", "b", "c")): error calling word_count(...): need 1 to 2 argument(s), got 3`},
	}

	for _, tc := range tcs {
		eval := excellent.NewEvaluator(excellent.DefaultEvaluationBudget)
		result, _, err := eval.Template(t.Context(), env, ctx, tc.template, nil)
		assert.Equal(t, "", result)
		assert.NotNil(t, err)

		if err != nil {
			assert.Equal(t, tc.errorMsg, err.Error(), "error message mismatch for template '%s'", tc.template)
		}
	}
}

func TestEvaluationBudget(t *testing.T) {
	env := envs.NewBuilder().Build()
	ctx := types.NewXObject(map[string]types.XValue{"name": types.NewXText("bob jones")})
	eval := excellent.NewEvaluator(excellent.DefaultEvaluationBudget)

	// expressions that stay within budget evaluate normally
	allowed := []string{
		`@(upper(name) & " (" & title(name) & ")")`,
		`@(join(foreach(split(name, " "), (w) => upper(w)), "-"))`,
		`@(repeat("=", 80))`,
	}
	for _, tpl := range allowed {
		_, _, err := eval.Template(t.Context(), env, ctx, tpl, nil)
		assert.NoError(t, err, "expected %s to be within budget", tpl)
	}

	// per-function limits can be composed to produce a value far larger than any single call, but the
	// per-evaluation cost budget bounds the whole evaluation regardless of how the limits are composed
	blocked := []struct {
		template string
		desc     string
	}{
		{`@(join(foreach(split(repeat("a ",500)," "), (v) => join(foreach(split(repeat("a ",500)," "), repeat, 1000), "")), ""))`, "nested text manufacturing"},
		{`@(join(foreach(split(repeat("a ",500)," "), (v) => foreach(split(repeat("a ",500)," "), repeat, 1000)), ""))`, "nested array manufacturing"},
		{`@(foreach(split(repeat("x ",500)," "), (a) => foreach(split(repeat("x ",500)," "), (b) => foreach(split(repeat("x ",500)," "), (c) => 1))))`, "pure iteration over tiny values"},
	}
	for _, tc := range blocked {
		_, _, err := eval.Template(t.Context(), env, ctx, tc.template, nil)
		if assert.Error(t, err, "expected %s to exceed budget", tc.desc) {
			assert.Contains(t, err.Error(), "expression is too complex to evaluate", "for %s", tc.desc)
		}
	}

	// the budget is per-evaluator, so a smaller one makes exhaustion easy to reach with modest values
	small := excellent.NewEvaluator(100)
	_, _, err := small.Template(t.Context(), env, ctx, `@(repeat("x", 50))`, nil)
	assert.NoError(t, err)
	_, _, err = small.Template(t.Context(), env, ctx, `@(repeat("x", 200))`, nil)
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "expression is too complex to evaluate")
	}

	// the budget is also wired for the Expression() entry point, and empty text can't be produced for free
	// (which would otherwise bypass the per-value floor and allow unbounded iteration)
	val, _ := eval.Expression(t.Context(), env, ctx, `foreach(split(repeat("x ",500)," "), (a) => foreach(split(repeat("x ",500)," "), (b) => foreach(split(repeat("x ",500)," "), (c) => "")))`)
	// the budget error is fatal, so it propagates verbatim rather than being wrapped with "error calling ..."
	assert.Same(t, types.ErrTooComplex, val)
	assert.Equal(t, "expression is too complex to evaluate", val.(*types.XError).Error())
}

func TestHasExpressions(t *testing.T) {
	topLevels := []string{"foo"}

	assert.False(t, excellent.HasExpressions("", topLevels))
	assert.False(t, excellent.HasExpressions("hi there", topLevels))
	assert.False(t, excellent.HasExpressions("hi {there}", topLevels))
	assert.False(t, excellent.HasExpressions("bob@gmail", topLevels))
	assert.False(t, excellent.HasExpressions("@(", topLevels))
	assert.True(t, excellent.HasExpressions("@foo", topLevels))
	assert.True(t, excellent.HasExpressions("hi @foo.x", topLevels))
	assert.True(t, excellent.HasExpressions("hi @(foo)", topLevels))
}
