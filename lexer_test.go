package expressionlanguage_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

func TestLexerTokenize(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		expr string
		want []el.Token
	}{
		{
			name: "whitespace_around_name",
			expr: "  a  ",
			want: []el.Token{
				{Type: el.TokenName, Value: "a", Cursor: 3},
			},
		},
		{
			name: "single_name",
			expr: "a",
			want: []el.Token{
				{Type: el.TokenName, Value: "a", Cursor: 1},
			},
		},
		{
			name: "string_literal",
			expr: `"foo"`,
			want: []el.Token{
				{Type: el.TokenString, Value: "foo", Cursor: 1},
			},
		},
		{
			name: "string_escapes",
			expr: `"foo\"bar\\baz"`,
			want: []el.Token{
				{Type: el.TokenString, Value: `foo"bar\baz`, Cursor: 1},
			},
		},
		{
			name: "integer",
			expr: "3",
			want: []el.Token{
				{Type: el.TokenNumber, Value: int64(3), Cursor: 1},
			},
		},
		{
			name: "range_without_spaces",
			expr: "23..26",
			want: []el.Token{
				{Type: el.TokenNumber, Value: int64(23), Cursor: 1},
				{Type: el.TokenOperator, Value: "..", Cursor: 3},
				{Type: el.TokenNumber, Value: int64(26), Cursor: 5},
			},
		},
		{
			name: "operator_collision_property_not_in",
			expr: "foo.not in [bar]",
			want: []el.Token{
				{Type: el.TokenName, Value: "foo", Cursor: 1},
				{Type: el.TokenPunctuation, Value: ".", Cursor: 4},
				{Type: el.TokenName, Value: "not", Cursor: 5},
				{Type: el.TokenOperator, Value: "in", Cursor: 9},
				{Type: el.TokenPunctuation, Value: "[", Cursor: 12},
				{Type: el.TokenName, Value: "bar", Cursor: 13},
				{Type: el.TokenPunctuation, Value: "]", Cursor: 16},
			},
		},
		{
			name: "leading_dot_float",
			expr: ".1234",
			want: []el.Token{
				{Type: el.TokenNumber, Value: float64(0.1234), Cursor: 1},
			},
		},
		{
			name: "underscored_float",
			expr: "188_165.1_178",
			want: []el.Token{
				{Type: el.TokenNumber, Value: float64(188165.1178), Cursor: 1},
			},
		},
		{
			name: "negative_exponent_float",
			expr: "-.7_189e+10",
			want: []el.Token{
				{Type: el.TokenOperator, Value: "-", Cursor: 1},
				{Type: el.TokenNumber, Value: float64(7189000000.0), Cursor: 2},
			},
		},
		{
			name: "comment_skipped",
			expr: "2 /* /* comment1 */ * 4",
			want: []el.Token{
				{Type: el.TokenNumber, Value: int64(2), Cursor: 1},
				{Type: el.TokenOperator, Value: "*", Cursor: 21},
				{Type: el.TokenNumber, Value: int64(4), Cursor: 23},
			},
		},
		{
			name: "comment_inside_string_preserved",
			expr: `"/* this is" ~ "not a comment */"`,
			want: []el.Token{
				{Type: el.TokenString, Value: "/* this is", Cursor: 1},
				{Type: el.TokenOperator, Value: "~", Cursor: 14},
				{Type: el.TokenString, Value: "not a comment */", Cursor: 16},
			},
		},
		{
			name: "null_safe_and_coalesce",
			expr: "foo?.bar?.[0] ?? baz",
			want: []el.Token{
				{Type: el.TokenName, Value: "foo", Cursor: 1},
				{Type: el.TokenPunctuation, Value: "?.", Cursor: 4},
				{Type: el.TokenName, Value: "bar", Cursor: 6},
				{Type: el.TokenPunctuation, Value: "?.", Cursor: 9},
				{Type: el.TokenPunctuation, Value: "[", Cursor: 11},
				{Type: el.TokenNumber, Value: int64(0), Cursor: 12},
				{Type: el.TokenPunctuation, Value: "]", Cursor: 13},
				{Type: el.TokenPunctuation, Value: "??", Cursor: 15},
				{Type: el.TokenName, Value: "baz", Cursor: 18},
			},
		},
		{
			name: "complex_expression",
			expr: `(3 + 5) ~ foo("bar").baz[4] - 1.99E+3 + ~qux`,
			want: []el.Token{
				{Type: el.TokenPunctuation, Value: "(", Cursor: 1},
				{Type: el.TokenNumber, Value: int64(3), Cursor: 2},
				{Type: el.TokenOperator, Value: "+", Cursor: 4},
				{Type: el.TokenNumber, Value: int64(5), Cursor: 6},
				{Type: el.TokenPunctuation, Value: ")", Cursor: 7},
				{Type: el.TokenOperator, Value: "~", Cursor: 9},
				{Type: el.TokenName, Value: "foo", Cursor: 11},
				{Type: el.TokenPunctuation, Value: "(", Cursor: 14},
				{Type: el.TokenString, Value: "bar", Cursor: 15},
				{Type: el.TokenPunctuation, Value: ")", Cursor: 20},
				{Type: el.TokenPunctuation, Value: ".", Cursor: 21},
				{Type: el.TokenName, Value: "baz", Cursor: 22},
				{Type: el.TokenPunctuation, Value: "[", Cursor: 25},
				{Type: el.TokenNumber, Value: int64(4), Cursor: 26},
				{Type: el.TokenPunctuation, Value: "]", Cursor: 27},
				{Type: el.TokenOperator, Value: "-", Cursor: 29},
				{Type: el.TokenNumber, Value: float64(1990), Cursor: 31},
				{Type: el.TokenOperator, Value: "+", Cursor: 39},
				{Type: el.TokenOperator, Value: "~", Cursor: 41},
				{Type: el.TokenName, Value: "qux", Cursor: 42},
			},
		},
	}

	lexer := el.NewLexer()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stream, err := lexer.Tokenize(tc.expr)
			if err != nil {
				t.Fatalf("Tokenize(%q) unexpected error: %v", tc.expr, err)
			}
			got := stream.Tokens()
			wantAll := append(append([]el.Token{}, tc.want...), el.Token{
				Type:   el.TokenEOF,
				Value:  nil,
				Cursor: len(tc.expr) + 1,
			})
			if len(got) != len(wantAll) {
				t.Fatalf("token count = %d, want %d\ngot:\n%s", len(got), len(wantAll), stream.String())
			}
			for i := range wantAll {
				if got[i] != wantAll[i] {
					t.Errorf("token[%d] = %#v, want %#v", i, got[i], wantAll[i])
				}
			}
		})
	}
}

func TestLexerQuotedWhitespacePreserved(t *testing.T) {
	t.Parallel()

	cases := []struct {
		expr string
		want string
	}{
		{"\"a\tb\"", "a\tb"},
		{"'a\nb'", "a\nb"},
		{"\"a\r\nb\"", "a\r\nb"},
		{"'a\vb'", "a\vb"},
		{"\"a\fb\"", "a\fb"},
		{`"a\nb"`, "a\nb"},
		{"\"a\\\"\tb\"", "a\"\tb"},
	}

	lexer := el.NewLexer()
	for _, tc := range cases {
		stream, err := lexer.Tokenize(tc.expr)
		if err != nil {
			t.Fatalf("Tokenize(%q) error: %v", tc.expr, err)
		}
		if stream.Current().Type != el.TokenString || stream.Current().Value != tc.want {
			t.Errorf("Tokenize(%q) = %#v, want string %q", tc.expr, stream.Current(), tc.want)
		}
	}
}

func TestLexerErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		expr       string
		wantSubstr string
	}{
		{
			name:       "unexpected_quote",
			expr:       "service(faulty.expression.example').dummyMethod()",
			wantSubstr: `Unexpected character "'" around position 33`,
		},
		{
			name:       "unclosed_paren",
			expr:       "service(unclosed.expression.dummyMethod()",
			wantSubstr: `Unclosed "(" around position 7`,
		},
		{
			name:       "unopened_paren",
			expr:       "service)not.opened.expression.dummyMethod()",
			wantSubstr: `Unexpected ")" around position 7`,
		},
		{
			name:       "unclosed_comment_1",
			expr:       "1 /* 2 * 3",
			wantSubstr: "Unclosed comment around position 2",
		},
		{
			name:       "unclosed_comment_2",
			expr:       "1 /* 2 */ + 3 /* 4",
			wantSubstr: "Unclosed comment around position 14",
		},
		{
			name:       "mismatched_bracket",
			expr:       `foo["some_key")`,
			wantSubstr: `Unclosed "[" around position 3`,
		},
	}

	lexer := el.NewLexer()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := lexer.Tokenize(tc.expr)
			if !errors.Is(err, el.ErrSyntax) {
				t.Fatalf("Tokenize(%q) err = %v, want ErrSyntax", tc.expr, err)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("err = %q, want substring %q", err.Error(), tc.wantSubstr)
			}
		})
	}
}

func TestLexerUnterminatedStringIsLinear(t *testing.T) {
	t.Parallel()

	expr := `"` + strings.Repeat(`\a`, 1000) + `\`
	lexer := el.NewLexer()
	start := time.Now()
	_, err := lexer.Tokenize(expr)
	elapsed := time.Since(start)
	if !errors.Is(err, el.ErrSyntax) {
		t.Fatalf("expected ErrSyntax, got %v", err)
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("tokenizing unterminated string took %v (possible quadratic regression)", elapsed)
	}
}
