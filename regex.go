// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

type compiledRegex struct {
	re        *regexp.Regexp
	checkUTF8 bool
}

// compilePCRERegex validates a PCRE-delimited pattern (such as "/^[a-z]+$/i" or
// "#foo#u"), translates supported PCRE flags to Go's linear-time RE2 syntax,
// and compiles it. Invalid delimiters or patterns return [*SyntaxError];
// unsupported backtracking constructs (lookarounds, backreferences) return
// [*SyntaxError] wrapping [ErrRegexUnsupported].
func compilePCRERegex(raw string, maxLen int) (*compiledRegex, error) {
	if len(raw) > maxLen {
		return nil, newSyntaxErrorWithCause(
			fmt.Sprintf(`Regexp length %d passed to "matches" exceeds maximum allowed length of %d bytes`, len(raw), maxLen),
			0, "", "", nil, ErrLimitExceeded,
		)
	}
	if len(raw) == 0 {
		return nil, NewSyntaxError(fmt.Sprintf(`Regexp "%s" passed to "matches" is not valid: Empty regular expression`, raw), 0, "", "", nil)
	}

	delim := raw[0]
	if isAlphaNum(delim) || delim == '\\' || isPCREWhitespace(delim) {
		return nil, NewSyntaxError(fmt.Sprintf(`Regexp "%s" passed to "matches" is not valid: Delimiter must not be alphanumeric, backslash, or NUL`, raw), 0, "", "", nil)
	}

	closing, paired := pairedDelimiter(delim)
	endIdx := -1
	depth := 1
	for i := 1; i < len(raw); i++ {
		if raw[i] == '\\' {
			i++ // skip escaped char
			continue
		}
		if paired {
			if raw[i] == delim {
				depth++
			} else if raw[i] == closing {
				depth--
				if depth == 0 {
					endIdx = i
					break
				}
			}
		} else if raw[i] == delim {
			endIdx = i
			break
		}
	}

	if endIdx < 0 {
		return nil, NewSyntaxError(fmt.Sprintf(`Regexp "%s" passed to "matches" is not valid: No ending delimiter '%c' found`, raw, closing), 0, "", "", nil)
	}

	body := raw[1:endIdx]
	flags := raw[endIdx+1:]

	var (
		flagI    bool
		flagM    bool
		flagS    bool
		flagX    bool
		flagU    bool
		flagUngr bool
		flagD    bool
		flagA    bool
	)
	for i := 0; i < len(flags); i++ {
		switch flags[i] {
		case 'i':
			flagI = true
		case 'm':
			flagM = true
		case 's':
			flagS = true
		case 'x':
			flagX = true
		case 'u':
			flagU = true
		case 'U':
			flagUngr = true
		case 'D':
			flagD = true
		case 'A':
			flagA = true
		case 'S', 'J', 'n':
			// Study / duplicate names / no-auto-capture modifiers (safe to ignore or handle).
		default:
			return nil, NewSyntaxError(fmt.Sprintf(`Regexp "%s" passed to "matches" is not valid: Unknown modifier '%c'`, raw, flags[i]), 0, "", "", nil)
		}
	}

	if flagU && !utf8.ValidString(body) {
		return nil, NewSyntaxError(fmt.Sprintf(`Regexp "%s" passed to "matches" is not valid: Invalid UTF-8 pattern`, raw), 0, "", "", nil)
	}

	// Unescape escaped closing/opening delimiters in the body.
	body = unescapeDelimiter(body, delim, closing, paired)

	if flagX {
		body = stripPCREExtended(body)
	}

	// PCRE /D makes $ match only at the very end of the string (unless /m is set).
	// In RE2 without (?m), $ already matches only end-of-text (unlike PCRE's default
	// trailing-newline allowance), so /D matches RE2's default behavior.
	_ = flagD

	var prefix strings.Builder
	if flagI || flagM || flagS || flagUngr {
		prefix.WriteString("(?")
		if flagI {
			prefix.WriteByte('i')
		}
		if flagM {
			prefix.WriteByte('m')
		}
		if flagS {
			prefix.WriteByte('s')
		}
		if flagUngr {
			prefix.WriteByte('U')
		}
		prefix.WriteByte(')')
	}

	pattern := body
	if flagA {
		pattern = `\A(?:` + pattern + `)`
	}
	re2Pattern := prefix.String() + pattern

	re, err := regexp.Compile(re2Pattern)
	if err != nil {
		cause := error(nil)
		if isUnsupportedPCREError(err) {
			cause = ErrRegexUnsupported
		}
		return nil, newSyntaxErrorWithCause(
			fmt.Sprintf(`Regexp "%s" passed to "matches" is not valid: %s`, raw, err.Error()),
			0, "", "", nil, cause,
		)
	}

	return &compiledRegex{
		re:        re,
		checkUTF8: flagU,
	}, nil
}

func (c *compiledRegex) match(rawPattern, subject string, maxInputBytes int) (int64, error) {
	if len(subject) > maxInputBytes {
		return 0, newRuntimeError(ErrLimitExceeded,
			`Regexp "%s" passed to "matches" failed: subject length %d exceeds limit %d.`,
			rawPattern, len(subject), maxInputBytes,
		)
	}
	if c.checkUTF8 && !utf8.ValidString(subject) {
		return 0, newRuntimeError(ErrRuntime,
			`Regexp "%s" passed to "matches" failed: Malformed UTF-8 characters, possibly incorrectly encoded.`,
			rawPattern,
		)
	}
	if c.re.MatchString(subject) {
		return 1, nil
	}
	return 0, nil
}

func isAlphaNum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func isPCREWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' || c == 0
}

func pairedDelimiter(c byte) (byte, bool) {
	switch c {
	case '(':
		return ')', true
	case '[':
		return ']', true
	case '{':
		return '}', true
	case '<':
		return '>', true
	default:
		return c, false
	}
}

func unescapeDelimiter(body string, delim, closing byte, paired bool) string {
	if !strings.ContainsRune(body, '\\') {
		return body
	}
	var b strings.Builder
	b.Grow(len(body))
	for i := 0; i < len(body); i++ {
		if body[i] == '\\' && i+1 < len(body) {
			next := body[i+1]
			if next == closing || (paired && next == delim) {
				// Keep backslash if the delimiter is a regex metacharacter.
				if isRegexMeta(next) {
					b.WriteByte('\\')
					b.WriteByte(next)
				} else {
					b.WriteByte(next)
				}
				i++
				continue
			}
			b.WriteByte('\\')
			b.WriteByte(next)
			i++
			continue
		}
		b.WriteByte(body[i])
	}
	return b.String()
}

func isRegexMeta(c byte) bool {
	switch c {
	case '.', '+', '*', '?', '(', ')', '|', '[', ']', '{', '}', '^', '$', '\\':
		return true
	default:
		return false
	}
}

// stripPCREExtended implements PCRE /x (free-spacing mode): ignores unescaped
// whitespace and # comments outside character classes.
func stripPCREExtended(body string) string {
	var b strings.Builder
	b.Grow(len(body))
	inClass := false
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c == '\\' && i+1 < len(body) {
			b.WriteByte(c)
			b.WriteByte(body[i+1])
			i++
			continue
		}
		if inClass {
			b.WriteByte(c)
			if c == ']' {
				inClass = false
			}
			continue
		}
		if c == '[' {
			inClass = true
			b.WriteByte(c)
			continue
		}
		if c == '#' {
			for i < len(body) && body[i] != '\n' {
				i++
			}
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' {
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func isUnsupportedPCREError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "invalid or unsupported Perl syntax") ||
		strings.Contains(msg, "invalid escape sequence")
}
