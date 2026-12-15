package expressionlanguage_test

import (
	"errors"
	"strings"
	"testing"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

func TestParserLintAndErrors(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	valid := []struct {
		name  string
		expr  string
		names []string
		flags el.ParseFlags
	}{
		{"valid_call_and_ternary", `foo["some_key"].callFunction(a ? b)`, []string{"foo", "a", "b"}, 0},
		{"valid_null_safe", `foo["some_key"]?.callFunction(a ? b)`, []string{"foo", "a", "b"}, 0},
		{"ignore_unknown_vars", `foo.bar`, nil, el.IgnoreUnknownVariables},
		{"ignore_unknown_funcs", `foo()`, nil, el.IgnoreUnknownFunctions},
		{"ignore_both", `foo(bar)`, nil, el.IgnoreUnknownVariables | el.IgnoreUnknownFunctions},
		{"trailing_comma_array", `[value1, value2, value3,]`, []string{"value1", "value2", "value3"}, 0},
		{"trailing_comma_hash", `{val1: value1, val2: value2, val3: value3,}`, []string{"value1", "value2", "value3"}, 0},
		{"operator_collision", `foo.not in [bar]`, []string{"foo", "bar"}, 0},
		{"comments", "1 /* comment */ + 1", nil, 0},
		{"multiline_comment", "/* multi\nline */ 'foo'", nil, 0},
	}

	for _, tc := range valid {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			t.Parallel()
			if err := engine.LintWithFlags(tc.expr, tc.names, tc.flags); err != nil {
				t.Fatalf("LintWithFlags(%q) unexpected error: %v", tc.expr, err)
			}
		})
	}

	invalid := []struct {
		name    string
		expr    string
		names   []string
		wantSub string
	}{
		{"unknown_var", "foo.bar", nil, `Variable "foo" is not valid around position 1`},
		{"unknown_var_suggestion", "foo > bar", []string{"foo", "baz"}, `Did you mean "baz"?`},
		{"unknown_func", "foo()", nil, `The function "foo" does not exist around position 1`},
		{"unknown_func_suggestion", "minn(1, 2)", nil, `Did you mean "min"?`},
		{"trailing_tokens", `foo["a"] foo["b"]`, []string{"foo"}, `Unexpected token "name" of value "foo" around position 10`},
		{"double_slash", `foo["some_key"] // 2`, []string{"foo"}, `Unexpected token "operator" of value "/" around position 18`},
		{"missing_comma_array", `[value1, value2 value3]`, []string{"value1", "value2", "value3"}, `An array element must be followed by a comma`},
		{"bad_hash_key", `{+: value1}`, []string{"value1"}, `A hash key must be a quoted string`},
		{"empty_subscript", `foo[]`, []string{"foo"}, `Unexpected token "punctuation" of value "]"`},
		{"hash_arrow", `{key => foo}`, []string{"foo"}, `Unexpected character "="`},
		{"invalid_postfix_string", `foo."bar"`, []string{"foo"}, `Expected name around position`},
		{"invalid_postfix_number", `foo.123`, []string{"foo"}, `Unexpected token "number"`},
		{"invalid_postfix_dot_bracket", `foo.[0]`, []string{"foo"}, `Expected name around position`},
		{"invalid_postfix_nullsafe_empty", `foo?.[]`, []string{"foo"}, `Unexpected token "punctuation" of value "]"`},
		{"trailing_dot", `node.`, []string{"node"}, `Unexpected end of expression around position 6`},
		{"invalid_comment_closing", `1 + no start */`, nil, `Variable "no" is not valid`},
		{"unclosed_comment", `1 /* no closing`, nil, `Unclosed comment`},
		{"double_closing_comment", `1 /* double closing */ */`, nil, `Unexpected token`},
	}

	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()
			err := engine.Lint(tc.expr, tc.names)
			if !errors.Is(err, el.ErrSyntax) {
				t.Fatalf("Lint(%q) err = %v, want ErrSyntax", tc.expr, err)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("Lint(%q) err = %q, want substring %q", tc.expr, err.Error(), tc.wantSub)
			}
		})
	}
}

func TestParserDeepNestingLimits(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	tooDeep := []struct {
		name string
		expr string
	}{
		{"unary_not", strings.Repeat("!", 300) + "1"},
		{"unary_minus", strings.Repeat("-", 300) + "1"},
		{"parens", strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300)},
		{"arrays", strings.Repeat("[", 300) + "1" + strings.Repeat("]", 300)},
		{"hashes", strings.Repeat("{a:", 300) + "1" + strings.Repeat("}", 300)},
		{"binary_ops", strings.Repeat("1+", 300) + "1"},
		{"properties", "a" + strings.Repeat(".b", 300)},
		{"array_accesses", "a" + strings.Repeat("[0]", 300)},
		{"ternaries", strings.Repeat("1?", 300) + "1" + strings.Repeat(":1", 300)},
		{"short_ternaries", strings.Repeat("(", 300) + "1" + strings.Repeat(" ?: 1)", 300)},
		{"binary_in_nested_parens", strings.Repeat("(", 20) + "1" + strings.Repeat(strings.Repeat(" + 1", 20)+")", 20)},
		{"properties_in_nested_parens", strings.Repeat("(", 20) + "a" + strings.Repeat(strings.Repeat(".b", 20)+")", 20)},
	}

	for _, tc := range tooDeep {
		t.Run("reject/"+tc.name, func(t *testing.T) {
			t.Parallel()
			err := engine.LintWithFlags(tc.expr, nil, el.IgnoreUnknownVariables)
			if !errors.Is(err, el.ErrSyntax) || !errors.Is(err, el.ErrLimitExceeded) {
				t.Fatalf("expected ErrSyntax+ErrLimitExceeded, got %v", err)
			}
			if !strings.Contains(err.Error(), "maximum nesting level is 256") {
				t.Errorf("unexpected error message: %v", err)
			}
		})
	}

	accepted := []struct {
		name  string
		expr  string
		names []string
	}{
		{"100_parens", strings.Repeat("(", 100) + "a" + strings.Repeat(" + 1)", 100), []string{"a"}},
		{"100_short_ternaries", strings.Repeat("(", 100) + "a" + strings.Repeat(" ?: a)", 100), []string{"a"}},
		{"64_chained_ternaries", strings.Repeat("a and a and a ? 1 : ", 64) + "0", []string{"a"}},
	}

	for _, tc := range accepted {
		t.Run("accept/"+tc.name, func(t *testing.T) {
			t.Parallel()
			if err := engine.Lint(tc.expr, tc.names); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestParsedExpressionDumpRoundTrip(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	values := map[string]any{
		"a":   int64(1),
		"b":   int64(2),
		"m":   "v",
		"n":   nil,
		"f":   false,
		"obj": el.NewObject("Obj").WithProperty("foo", "bar"),
	}
	names := []string{"a", "b", "m", "n", "f", "obj"}

	expressions := []string{
		`(m ?? a) ~ "s"`,
		`(m ?? f) ? 1 : 2`,
		`-(n ?? 3)`,
		`(n ?? a) * 2 + b`,
		`(n ?? obj).foo`,
		`max(n ?? a, (n ?? b) * 2)`,
		`n ?? a ?? b`,
		`obj?.foo ?? n`,
		`(null)?.foo ?? m`,
		`a - (b - a) * -(a ** b ** 2)`,
		`not (f or a > b) and a in [1, 2]`,
		`(f ? a : b) ~ (f ?: m)`,
		`{(m ~ "k"): [a, -b], "x": obj.foo}["vk"][1]`,
		`"a\tb\nc\rd\ve\ff" ~ m`,
		`0.30000000000000004 - 0.3`,
		`1e3 === 1000`,
	}

	for _, expr := range expressions {
		t.Run(expr, func(t *testing.T) {
			t.Parallel()
			parsed, err := engine.Parse(expr, names)
			if err != nil {
				t.Fatalf("Parse(%q): %v", expr, err)
			}
			dump := parsed.Dump()

			origVal, err := engine.Evaluate(expr, values)
			if err != nil {
				t.Fatalf("Evaluate(%q): %v", expr, err)
			}
			dumpVal, err := engine.Evaluate(dump, values)
			if err != nil {
				t.Fatalf("Evaluate(dump %q): %v", dump, err)
			}
			if origVal != dumpVal {
				t.Errorf("orig=%#v != dump=%#v (dump=%q)", origVal, dumpVal, dump)
			}

			reparsed, err := engine.Parse(dump, names)
			if err != nil {
				t.Fatalf("reparse(%q): %v", dump, err)
			}
			if reparsed.Dump() != dump {
				t.Errorf("second dump %q != first dump %q", reparsed.Dump(), dump)
			}
		})
	}
}
