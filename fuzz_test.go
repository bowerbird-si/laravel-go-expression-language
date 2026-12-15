package expressionlanguage_test

import (
	"testing"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

func FuzzLexerTokenize(f *testing.F) {
	seeds := []string{
		"",
		"1 + 2 * 3",
		`foo.bar?.baz[0] ?? "default"`,
		`"a\nb\"c\\d\x41\101"`,
		"23..26",
		"foo.not in [bar]",
		"/* comment */ 1 + 2",
		"1 /* unclosed",
		`"\a\a\a\`,
		"((([[[{{{",
		"-.7_189e+10",
		`"abc" matches "/^[a-z]+$/i"`,
	}
	for _, s := range seeds {
		f.Add(s)
	}
	limits := el.DefaultLimits()
	limits.MaxExpressionLength = 4096
	limits.MaxTokens = 512
	lexer, err := el.NewLexerWithLimits(limits)
	if err != nil {
		f.Fatalf("NewLexerWithLimits: %v", err)
	}
	f.Fuzz(func(t *testing.T, input string) {
		_, _ = lexer.Tokenize(input)
	})
}

func FuzzParseAndEvaluate(f *testing.F) {
	seeds := []string{
		"1 + 2",
		"a ? b : c",
		"a ?: b",
		"foo?.bar.baz ?? 42",
		"1..10",
		`s matches "/^[a-z]+$/i"`,
		`{a: 1, (b): [1, 2, 3]}`,
		`min(1, 2, 3) + max([4, 5]) + count([1, 2])`,
		`not (a and b) xor (c or d)`,
		`a ** b ** 2`,
		`s starts with "he" and s ends with "lo" and s contains "ell"`,
	}
	for _, s := range seeds {
		f.Add(s)
	}

	limits := el.DefaultLimits()
	limits.MaxExpressionLength = 2048
	limits.MaxTokens = 256
	limits.MaxNodes = 256
	limits.MaxNestingDepth = 32
	limits.MaxSteps = 500
	limits.MaxMemoryBytes = 16384
	limits.MaxRangeLength = 100
	limits.MaxStringLength = 1024
	limits.MaxRegexLength = 256
	limits.MaxRegexInputBytes = 1024
	limits.MaxCacheEntries = 32

	engine, err := el.New(el.WithLimits(limits))
	if err != nil {
		f.Fatalf("New: %v", err)
	}

	vals := map[string]any{
		"a":   int64(1),
		"b":   int64(2),
		"c":   true,
		"d":   false,
		"s":   "hello",
		"foo": el.NewObject("Foo").WithProperty("bar", el.NewObject("Bar").WithProperty("baz", "ok")),
	}
	names := []string{"a", "b", "c", "d", "s", "foo"}

	f.Fuzz(func(t *testing.T, expr string) {
		_ = engine.Lint(expr, names)
		parsed, err := engine.Parse(expr, names)
		if err != nil {
			return
		}
		_ = parsed.Dump()
		_, _ = engine.EvaluateParsed(parsed, vals)
	})
}

func FuzzMatchesRegex(f *testing.F) {
	seeds := []struct {
		pattern string
		subject string
	}{
		{"/^[a-z]+$/i", "Hello"},
		{"#foo#u", "foo\xff"},
		{"{a+b}msx", "a\nb"},
		{"/(a)\\1/", "aa"},
		{"/unclosed", "abc"},
		{"", ""},
	}
	for _, s := range seeds {
		f.Add(s.pattern, s.subject)
	}

	limits := el.DefaultLimits()
	limits.MaxRegexLength = 256
	limits.MaxRegexInputBytes = 512
	limits.MaxSteps = 200
	engine, err := el.New(el.WithLimits(limits))
	if err != nil {
		f.Fatalf("New: %v", err)
	}
	parsed, err := engine.Parse(`subject matches pattern`, []string{"subject", "pattern"})
	if err != nil {
		f.Fatalf("Parse: %v", err)
	}

	f.Fuzz(func(t *testing.T, pattern, subject string) {
		_, _ = engine.EvaluateParsed(parsed, map[string]any{
			"pattern": pattern,
			"subject": subject,
		})
	})
}
