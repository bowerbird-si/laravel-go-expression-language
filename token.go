// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"fmt"
	"strings"
)

// TokenType classifies a lexical token produced by [Lexer.Tokenize].
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Token::*_TYPE constants.
type TokenType string

const (
	// TokenEOF marks the end of an expression.
	TokenEOF TokenType = "end of expression"
	// TokenName marks an identifier or boolean/null keyword.
	TokenName TokenType = "name"
	// TokenNumber marks an integer or floating-point numeric literal.
	TokenNumber TokenType = "number"
	// TokenString marks a single- or double-quoted string literal.
	TokenString TokenType = "string"
	// TokenOperator marks a unary or binary operator.
	TokenOperator TokenType = "operator"
	// TokenPunctuation marks brackets, commas, colons, dots, "?", "?.", and "??".
	TokenPunctuation TokenType = "punctuation"
)

// Token represents a single token in a [TokenStream].
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Token.
type Token struct {
	// Type is the token kind.
	Type TokenType
	// Value holds the parsed value: string for Name/String/Operator/Punctuation,
	// int64 or float64 for Number, or nil for EOF.
	Value any
	// Cursor is the 1-based byte offset of the token in the expression.
	Cursor int
}

// String returns the Symfony-formatted string representation of the token.
func (t Token) String() string {
	val := ""
	if t.Value != nil {
		val = formatTokenValue(t.Value)
	}
	return fmt.Sprintf("%3d %-11s %s", t.Cursor, strings.ToUpper(string(t.Type)), val)
}

// Test reports whether the token matches typ and (when value is non-empty) value.
//
// PHP equivalent: Token::test($type, $value = null).
func (t Token) Test(typ TokenType, value string) bool {
	if t.Type != typ {
		return false
	}
	if value == "" {
		return true
	}
	return formatTokenValue(t.Value) == value
}

// TestType reports whether the token has the given type.
func (t Token) TestType(typ TokenType) bool {
	return t.Type == typ
}

func formatTokenValue(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

// TokenStream is a cursor over a slice of [Token] values produced by [Lexer].
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\TokenStream.
type TokenStream struct {
	tokens     []Token
	position   int
	expression string
}

// NewTokenStream constructs a [TokenStream] from tokens and the normalized
// expression string.
func NewTokenStream(tokens []Token, expression string) *TokenStream {
	if len(tokens) == 0 {
		tokens = []Token{{Type: TokenEOF, Value: nil, Cursor: 1}}
	}
	return &TokenStream{
		tokens:     tokens,
		position:   0,
		expression: expression,
	}
}

// Current returns the token at the current cursor position.
func (s *TokenStream) Current() Token {
	if s == nil || len(s.tokens) == 0 || s.position < 0 || s.position >= len(s.tokens) {
		return Token{Type: TokenEOF, Value: nil, Cursor: 1}
	}
	return s.tokens[s.position]
}

// Tokens returns a copy of all tokens in the stream.
func (s *TokenStream) Tokens() []Token {
	if s == nil {
		return nil
	}
	out := make([]Token, len(s.tokens))
	copy(out, s.tokens)
	return out
}

// Expression returns the normalized expression string associated with this stream.
func (s *TokenStream) Expression() string {
	if s == nil {
		return ""
	}
	return s.expression
}

// IsEOF reports whether the current token is [TokenEOF].
func (s *TokenStream) IsEOF() bool {
	if s == nil || len(s.tokens) == 0 || s.position < 0 || s.position >= len(s.tokens) {
		return true
	}
	return s.tokens[s.position].Type == TokenEOF
}

// Next advances the stream by one token, returning a [*SyntaxError] if it
// advances past EOF.
func (s *TokenStream) Next() error {
	if s == nil || len(s.tokens) == 0 {
		return NewSyntaxError("Unexpected end of expression.", 1, "", "", nil)
	}
	nextPos := s.position + 1
	if nextPos >= len(s.tokens) {
		return NewSyntaxError("Unexpected end of expression.", s.Current().Cursor, s.expression, "", nil)
	}
	s.position = nextPos
	return nil
}

// Expect verifies that the current token matches typ (and value, if non-empty)
// and advances the stream.
func (s *TokenStream) Expect(typ TokenType, value string, message string) error {
	tok := s.Current()
	if !tok.Test(typ, value) {
		prefix := ""
		if message != "" {
			prefix = message + ". "
		}
		valExpect := ""
		if value != "" {
			valExpect = fmt.Sprintf(` with value "%s"`, value)
		}
		msg := fmt.Sprintf(`%sUnexpected token "%s" of value "%s" ("%s" expected%s).`,
			prefix, tok.Type, formatTokenValue(tok.Value), typ, valExpect)
		return NewSyntaxError(msg, tok.Cursor, s.expression, "", nil)
	}
	return s.Next()
}

// String renders every token on its own line, matching PHP's TokenStream::__toString().
func (s *TokenStream) String() string {
	lines := make([]string, len(s.tokens))
	for i, tok := range s.tokens {
		lines[i] = tok.String()
	}
	return strings.Join(lines, "\n")
}
