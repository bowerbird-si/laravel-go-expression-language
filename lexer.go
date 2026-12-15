// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"fmt"
	"strconv"
	"strings"
)

// Lexer tokenizes expression strings into a [*TokenStream].
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Lexer.
type Lexer struct {
	maxExpressionLength int
	maxTokens           int
}

// NewLexer returns a [*Lexer] using [DefaultLimits].
func NewLexer() *Lexer {
	return &Lexer{
		maxExpressionLength: DefaultMaxExpressionLength,
		maxTokens:           DefaultMaxTokens,
	}
}

// NewLexerWithLimits returns a [*Lexer] bounded by limits.
func NewLexerWithLimits(limits Limits) (*Lexer, error) {
	norm, err := limits.normalize()
	if err != nil {
		return nil, err
	}
	return &Lexer{
		maxExpressionLength: norm.MaxExpressionLength,
		maxTokens:           norm.MaxTokens,
	}, nil
}

type openBracket struct {
	ch     byte
	cursor int
}

// wordOperators lists multi-character and word operators in the exact priority
// order used by Symfony's Lexer.php ("not in" before "not", etc.).
var wordOperators = []string{
	"starts with",
	"ends with",
	"contains",
	"matches",
	"not in",
	"not",
	"xor",
	"and",
	"or",
	"in",
}

// symbolOperators lists non-word operators ordered longest-first.
var symbolOperators = []string{
	"===", "!==",
	"||", "&&", "==", "!=", ">=", "<=", "..", "**", "<<", ">>",
	"!", "|", "^", "&", "<", ">", "+", "-", "~", "*", "/", "%",
}

// Tokenize converts expression into a [*TokenStream].
//
// PHP equivalent: Lexer::tokenize(string $expression): TokenStream.
func (l *Lexer) Tokenize(expression string) (*TokenStream, error) {
	maxLen := l.maxExpressionLength
	if maxLen <= 0 {
		maxLen = DefaultMaxExpressionLength
	}
	maxTokens := l.maxTokens
	if maxTokens <= 0 {
		maxTokens = DefaultMaxTokens
	}
	if len(expression) > maxLen {
		return nil, newSyntaxErrorWithCause(
			fmt.Sprintf("Expression length %d exceeds the maximum allowed length of %d bytes.", len(expression), maxLen),
			0, "", "", nil, ErrLimitExceeded,
		)
	}

	original := expression
	normalized := normalizeWhitespace(expression)
	n := len(normalized)
	cursor := 0

	tokens := make([]Token, 0, min(64, n/2+2))
	brackets := make([]openBracket, 0, 16)

	appendToken := func(tok Token) error {
		if len(tokens) >= maxTokens {
			return newSyntaxErrorWithCause(
				fmt.Sprintf("Expression exceeds the maximum token count of %d.", maxTokens),
				tok.Cursor, normalized, "", nil, ErrLimitExceeded,
			)
		}
		tokens = append(tokens, tok)
		return nil
	}

	for cursor < n {
		ch := normalized[cursor]
		if ch == ' ' {
			cursor++
			continue
		}

		// 1. Numbers: (?:\.LNUM|LNUM(?:\.(?!\.)LNUM?)?)(?:[eE][+-]?LNUM)?
		if numLen, ok := scanNumber(normalized, cursor); ok {
			val, err := parsePHPNumber(normalized[cursor : cursor+numLen])
			if err != nil {
				return nil, NewSyntaxError(err.Error(), cursor+1, normalized, "", nil)
			}
			if err := appendToken(Token{Type: TokenNumber, Value: val, Cursor: cursor + 1}); err != nil {
				return nil, err
			}
			cursor += numLen
			continue
		}

		// 2. Opening brackets: ( [ {
		if ch == '(' || ch == '[' || ch == '{' {
			brackets = append(brackets, openBracket{ch: ch, cursor: cursor})
			if err := appendToken(Token{Type: TokenPunctuation, Value: string(ch), Cursor: cursor + 1}); err != nil {
				return nil, err
			}
			cursor++
			continue
		}

		// 3. Closing brackets: ) ] }
		if ch == ')' || ch == ']' || ch == '}' {
			if len(brackets) == 0 {
				return nil, NewSyntaxError(fmt.Sprintf(`Unexpected "%c".`, ch), cursor, normalized, "", nil)
			}
			top := brackets[len(brackets)-1]
			brackets = brackets[:len(brackets)-1]
			if ch != matchingBracket(top.ch) {
				return nil, NewSyntaxError(fmt.Sprintf(`Unclosed "%c".`, top.ch), top.cursor, normalized, "", nil)
			}
			if err := appendToken(Token{Type: TokenPunctuation, Value: string(ch), Cursor: cursor + 1}); err != nil {
				return nil, err
			}
			cursor++
			continue
		}

		// 4. Quoted strings ("..." or '...') — linear scan, preserves raw bytes from original.
		if ch == '"' || ch == '\'' {
			endIdx, ok := scanQuotedString(normalized, cursor)
			if !ok {
				return nil, NewSyntaxError(fmt.Sprintf(`Unexpected character "%c".`, ch), cursor, normalized, "", nil)
			}
			rawInner := original[cursor+1 : endIdx-1]
			unescaped := stripCSlashes(rawInner)
			if err := appendToken(Token{Type: TokenString, Value: unescaped, Cursor: cursor + 1}); err != nil {
				return nil, err
			}
			cursor = endIdx
			continue
		}

		// 5. Block comments: /* ... */
		if ch == '/' && cursor+1 < n && normalized[cursor+1] == '*' {
			rel := strings.Index(normalized[cursor+2:], "*/")
			if rel < 0 {
				return nil, NewSyntaxError("Unclosed comment.", cursor, normalized, "", nil)
			}
			cursor = cursor + 2 + rel + 2
			continue
		}

		// 6. Operators (word operators with boundary checks, plus symbol operators).
		if op, ok := scanOperator(normalized, cursor); ok {
			if err := appendToken(Token{Type: TokenOperator, Value: op, Cursor: cursor + 1}); err != nil {
				return nil, err
			}
			cursor += len(op)
			continue
		}

		// 7. Null-safe (?.) and null-coalescing (??).
		if ch == '?' && cursor+1 < n && normalized[cursor+1] == '.' {
			if err := appendToken(Token{Type: TokenPunctuation, Value: "?.", Cursor: cursor + 1}); err != nil {
				return nil, err
			}
			cursor += 2
			continue
		}
		if ch == '?' && cursor+1 < n && normalized[cursor+1] == '?' {
			if err := appendToken(Token{Type: TokenPunctuation, Value: "??", Cursor: cursor + 1}); err != nil {
				return nil, err
			}
			cursor += 2
			continue
		}

		// 8. Punctuation: . , ? :
		if ch == '.' || ch == ',' || ch == '?' || ch == ':' {
			if err := appendToken(Token{Type: TokenPunctuation, Value: string(ch), Cursor: cursor + 1}); err != nil {
				return nil, err
			}
			cursor++
			continue
		}

		// 9. Names / identifiers: [a-zA-Z_\x7f-\xff][a-zA-Z0-9_\x7f-\xff]*
		if isIdentStart(ch) {
			start := cursor
			cursor++
			for cursor < n && isIdentPart(normalized[cursor]) {
				cursor++
			}
			if err := appendToken(Token{Type: TokenName, Value: normalized[start:cursor], Cursor: start + 1}); err != nil {
				return nil, err
			}
			continue
		}

		// 10. Unlexable character.
		return nil, NewSyntaxError(fmt.Sprintf(`Unexpected character "%c".`, ch), cursor, normalized, "", nil)
	}

	tokens = append(tokens, Token{Type: TokenEOF, Value: nil, Cursor: cursor + 1})

	if len(brackets) > 0 {
		top := brackets[len(brackets)-1]
		return nil, NewSyntaxError(fmt.Sprintf(`Unclosed "%c".`, top.ch), top.cursor, normalized, "", nil)
	}

	return NewTokenStream(tokens, normalized), nil
}

func normalizeWhitespace(s string) string {
	needsChange := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\r', '\n', '\t', '\v', '\f':
			needsChange = true
		}
		if needsChange {
			break
		}
	}
	if !needsChange {
		return s
	}
	b := []byte(s)
	for i, c := range b {
		switch c {
		case '\r', '\n', '\t', '\v', '\f':
			b[i] = ' '
		}
	}
	return string(b)
}

func matchingBracket(open byte) byte {
	switch open {
	case '(':
		return ')'
	case '[':
		return ']'
	case '{':
		return '}'
	default:
		return 0
	}
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c >= 0x7f
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || isDigit(c)
}

// isValidIdentifier reports whether s matches PHP's /[a-zA-Z_\x7f-\xff][a-zA-Z0-9_\x7f-\xff]*/A
// (at least a prefix match, matching Parser.php line 418 for single-word operators like "not" or "matches",
// and rejecting multi-word operators like "not in" or symbol operators).
func isValidPropertyOperator(s string) bool {
	if len(s) == 0 || !isIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isIdentPart(s[i]) {
			return false
		}
	}
	return true
}

// scanLNum scans [0-9]+(_[0-9]+)* starting at pos.
func scanLNum(s string, pos int) int {
	n := len(s)
	if pos >= n || !isDigit(s[pos]) {
		return 0
	}
	i := pos + 1
	for i < n {
		if isDigit(s[i]) {
			i++
		} else if s[i] == '_' && i+1 < n && isDigit(s[i+1]) {
			i += 2
		} else {
			break
		}
	}
	return i - pos
}

// scanNumber matches Symfony's number literal pattern:
// (?:\.(?&LNUM)|(?&LNUM)(?:\.(?!\.)(?&LNUM)?)?)(?:[eE][+-]?(?&LNUM))?
func scanNumber(s string, pos int) (int, bool) {
	n := len(s)
	i := pos
	if i >= n {
		return 0, false
	}

	if s[i] == '.' {
		fracLen := scanLNum(s, i+1)
		if fracLen == 0 {
			return 0, false
		}
		i += 1 + fracLen
	} else if isDigit(s[i]) {
		intLen := scanLNum(s, i)
		i += intLen
		if i < n && s[i] == '.' {
			// Negative lookahead (?!\.) prevents consuming ".." range operator.
			if i+1 >= n || s[i+1] != '.' {
				i++
				i += scanLNum(s, i)
			}
		}
	} else {
		return 0, false
	}

	// Optional exponent: [eE][+-]?LNUM
	if i < n && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < n && (s[j] == '+' || s[j] == '-') {
			j++
		}
		expLen := scanLNum(s, j)
		if expLen > 0 {
			i = j + expLen
		}
	}

	return i - pos, true
}

// parsePHPNumber reproduces PHP's `0 + str_replace('_', ”, $raw)`.
// Any literal containing '.', 'e', or 'E' (or overflowing int64) produces float64;
// otherwise int64.
func parsePHPNumber(raw string) (any, error) {
	cleaned := strings.ReplaceAll(raw, "_", "")
	isFloat := strings.ContainsAny(cleaned, ".eE")
	if !isFloat {
		if iv, err := strconv.ParseInt(cleaned, 10, 64); err == nil {
			return iv, nil
		}
	}
	fv, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		// PHP converts overflowing numeric literals to INF (float64) rather than erroring.
		if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange {
			return fv, nil
		}
		return nil, fmt.Errorf("invalid number literal %q", raw)
	}
	return fv, nil
}

// scanQuotedString linearly scans a single- or double-quoted string with
// backslash escapes. Returns the index immediately after the closing quote.
func scanQuotedString(s string, pos int) (int, bool) {
	quote := s[pos]
	n := len(s)
	i := pos + 1
	for i < n {
		c := s[i]
		if c == '\\' {
			if i+1 >= n {
				return 0, false
			}
			i += 2
			continue
		}
		if c == quote {
			return i + 1, true
		}
		i++
	}
	return 0, false
}

// scanOperator matches Symfony's operator rules at pos.
func scanOperator(s string, pos int) (string, bool) {
	n := len(s)
	prevOK := pos == 0 || s[pos-1] == ' ' || s[pos-1] == '('

	if prevOK {
		for _, op := range wordOperators {
			end := pos + len(op)
			if end < n && s[pos:end] == op && (s[end] == ' ' || s[end] == '(') {
				return op, true
			}
		}
	}

	for _, op := range symbolOperators {
		end := pos + len(op)
		if end <= n && s[pos:end] == op {
			return op, true
		}
	}

	return "", false
}

// stripCSlashes reproduces PHP's stripcslashes() behavior on string literal contents.
func stripCSlashes(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	out := make([]byte, 0, len(s))
	n := len(s)
	for i := 0; i < n; i++ {
		if s[i] != '\\' || i+1 >= n {
			out = append(out, s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 'a':
			out = append(out, '\a')
		case 't':
			out = append(out, '\t')
		case 'v':
			out = append(out, '\v')
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case '\\':
			out = append(out, '\\')
		case 'x':
			// Up to 2 hex digits (matching PHP stripcslashes).
			val := byte(0)
			digits := 0
			for digits < 2 && i+1 < n {
				h, ok := hexValue(s[i+1])
				if !ok {
					break
				}
				val = (val << 4) | h
				i++
				digits++
			}
			if digits > 0 {
				out = append(out, val)
			} else {
				out = append(out, 'x')
			}
		case '0', '1', '2', '3', '4', '5', '6', '7':
			// Up to 3 octal digits, truncated to 1 byte (mod 256), matching PHP stripcslashes.
			val := uint32(s[i] - '0')
			digits := 1
			for digits < 3 && i+1 < n && s[i+1] >= '0' && s[i+1] <= '7' {
				i++
				val = (val << 3) | uint32(s[i]-'0')
				digits++
			}
			out = append(out, byte(val&0xff))
		default:
			out = append(out, s[i])
		}
	}
	return string(out)
}

func hexValue(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}
