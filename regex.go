// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"sync"
	"unicode/utf8"
)

// maxRegexProgInsts bounds the compiled RE2 bytecode program size so short
// source patterns with nested counted repetitions (e.g. "a{100}{100}") cannot
// expand into huge DFAs in memory or CPU.
const maxRegexProgInsts = 4096

type compiledRegex struct {
	re        *regexp.Regexp
	checkUTF8 bool
	progCost  int
}

// regexCacheManager coordinates bounded LRU caching and single-flight
// compilation so concurrent misses for the same pattern do not duplicate work.
type regexCacheManager struct {
	lru      *lruCache[string, *compiledRegex]
	mu       sync.Mutex
	inFlight map[string]*regexCall
}

type regexCall struct {
	done chan struct{}
	res  *compiledRegex
	err  error
}

func newRegexCacheManager(capacity int) *regexCacheManager {
	maxTotalInsts := max(maxRegexProgInsts, capacity*128)
	return &regexCacheManager{
		lru:      newWeightedLRUCache[string, *compiledRegex](capacity, maxTotalInsts),
		inFlight: make(map[string]*regexCall),
	}
}

func (m *regexCacheManager) getOrCompile(raw string, maxLen int) (*compiledRegex, error) {
	if len(raw) > maxLen {
		return nil, newSyntaxErrorWithCause(
			fmt.Sprintf(`Regexp length %d passed to "matches" exceeds maximum allowed length of %d bytes`, len(raw), maxLen),
			0, "", "", nil, ErrLimitExceeded,
		)
	}
	if m != nil && m.lru != nil {
		if cached, ok := m.lru.get(raw); ok {
			return cached, nil
		}
	}
	if m == nil {
		return compilePCRERegex(raw, maxLen)
	}

	m.mu.Lock()
	if m.lru != nil {
		if cached, ok := m.lru.get(raw); ok {
			m.mu.Unlock()
			return cached, nil
		}
	}
	if call, ok := m.inFlight[raw]; ok {
		m.mu.Unlock()
		<-call.done
		return call.res, call.err
	}
	call := &regexCall{done: make(chan struct{})}
	m.inFlight[raw] = call
	m.mu.Unlock()

	res, err := compilePCRERegex(raw, maxLen)

	m.mu.Lock()
	call.res = res
	call.err = err
	close(call.done)
	delete(m.inFlight, raw)
	if err == nil && m.lru != nil {
		m.lru.setWeighted(raw, res, max(res.progCost, 1))
	}
	m.mu.Unlock()

	return res, err
}

// compilePCRERegex validates a PCRE-delimited pattern (such as "/^[a-z]+$/i" or
// "#foo#u"), translates supported PCRE flags in a single syntax-aware pass to
// Go's linear-time RE2 syntax, enforces compiled program size bounds, and
// compiles it.
func compilePCRERegex(raw string, maxLen int) (*compiledRegex, error) {
	if len(raw) > maxLen {
		return nil, newSyntaxErrorWithCause(
			fmt.Sprintf(`Regexp length %d passed to "matches" exceeds maximum allowed length of %d bytes`, len(raw), maxLen),
			0, "", "", nil, ErrLimitExceeded,
		)
	}
	if len(raw) == 0 {
		return nil, NewSyntaxError(`Regexp passed to "matches" is not valid: Empty regular expression`, 0, "", "", nil)
	}

	delim := raw[0]
	if isAlphaNum(delim) || delim == '\\' || isPCREWhitespace(delim) {
		return nil, NewSyntaxError(`Regexp passed to "matches" is not valid: Delimiter must not be alphanumeric, backslash, or NUL`, 0, "", "", nil)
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
		return nil, NewSyntaxError(`Regexp passed to "matches" is not valid: No ending delimiter found`, 0, "", "", nil)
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
			// Study / duplicate names / no-auto-capture modifiers.
		default:
			return nil, NewSyntaxError(`Regexp passed to "matches" is not valid: Unknown modifier`, 0, "", "", nil)
		}
	}

	if flagU && !utf8.ValidString(body) {
		return nil, NewSyntaxError(`Regexp passed to "matches" is not valid: Invalid UTF-8 pattern`, 0, "", "", nil)
	}

	// Single syntax-aware translation pass: preserves literal escapes across
	// delimiter unescaping, character classes, \Q...\E quotes, /x comments,
	// and non-/m non-/D terminal trailing-newline $ semantics.
	translated, err := translatePCREBody(body, delim, closing, paired, flagX, !flagM && !flagD)
	if err != nil {
		return nil, err
	}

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

	pattern := translated
	if flagA {
		pattern = `\A(?:` + pattern + `)`
	}
	re2Pattern := prefix.String() + pattern

	// Parse and compile to RE2 syntax.Prog first to reject oversized expanded
	// repetition programs before regexp.Compile allocates the full engine.
	parsedSyn, err := syntax.Parse(re2Pattern, syntax.Perl)
	if err != nil {
		cause := error(nil)
		if se, ok := err.(*syntax.Error); ok && se.Code == syntax.ErrLarge {
			cause = ErrLimitExceeded
		} else if isUnsupportedPCREError(err) {
			cause = ErrRegexUnsupported
		}
		return nil, newSyntaxErrorWithCause(
			`Regexp passed to "matches" is not valid`,
			0, "", "", nil, cause,
		)
	}
	simp := parsedSyn.Simplify()
	prog, err := syntax.Compile(simp)
	if err != nil {
		return nil, NewSyntaxError(`Regexp passed to "matches" is not valid`, 0, "", "", nil)
	}
	progCost := len(prog.Inst)
	if progCost > maxRegexProgInsts {
		return nil, newSyntaxErrorWithCause(
			fmt.Sprintf(`Regexp passed to "matches" exceeds maximum compiled complexity (%d > %d)`, progCost, maxRegexProgInsts),
			0, "", "", nil, ErrLimitExceeded,
		)
	}

	re, err := regexp.Compile(re2Pattern)
	if err != nil {
		cause := error(nil)
		if isUnsupportedPCREError(err) {
			cause = ErrRegexUnsupported
		}
		return nil, newSyntaxErrorWithCause(
			`Regexp passed to "matches" is not valid`,
			0, "", "", nil, cause,
		)
	}

	return &compiledRegex{
		re:        re,
		checkUTF8: flagU,
		progCost:  progCost,
	}, nil
}

func (c *compiledRegex) match(st *evalState, _ string, subject string, maxInputBytes int) (int64, error) {
	if len(subject) > maxInputBytes {
		return 0, newRuntimeError(ErrLimitExceeded,
			`Regexp passed to "matches" failed: subject length %d exceeds limit %d.`,
			len(subject), maxInputBytes,
		)
	}
	if c.checkUTF8 && !utf8.ValidString(subject) {
		return 0, newRuntimeError(ErrRuntime,
			`Regexp passed to "matches" failed: Malformed UTF-8 characters, possibly incorrectly encoded.`,
		)
	}
	// Charge match work proportional to subject length and compiled program cost.
	if st != nil {
		workSteps := 1 + (len(subject)*max(c.progCost, 1))/16384
		if err := st.addSteps(workSteps); err != nil {
			return 0, err
		}
	}
	if c.re.MatchString(subject) {
		return 1, nil
	}
	return 0, nil
}

// translatePCREBody performs a single syntax-aware pass over body:
//   - Tracks \Q...\E quoted literal runs (no unescaping, no /x stripping, no $ rewrite).
//   - Tracks [...] character classes (including leading ] or ^]), preserving \- and \].
//   - Unescapes \<delim> only when safe (never turning \# into a /x comment, never
//     dropping backslash before regex metacharacters or class metacharacters).
//   - Under /x, strips unescaped whitespace and #...\n comments outside classes and \Q...\E.
//   - When phpTrailingNewlineDollar is true (!/m and !/D), rewrites unescaped $ outside
//     classes and \Q...\E to (?:\n?\z) to match PHP PCRE's default $ behavior.
func translatePCREBody(body string, delim, closing byte, paired, flagX, phpTrailingNewlineDollar bool) (string, error) {
	var b strings.Builder
	b.Grow(len(body) + 16)

	inClass := false
	classStart := 0
	inQuote := false
	parenDepth := 0

	for i := 0; i < len(body); i++ {
		c := body[i]

		if inQuote {
			if c == '\\' && i+1 < len(body) && body[i+1] == 'E' {
				b.WriteString(`\E`)
				i++
				inQuote = false
				continue
			}
			b.WriteByte(c)
			continue
		}

		if c == '\\' && i+1 < len(body) {
			next := body[i+1]
			if next == 'Q' && !inClass {
				b.WriteString(`\Q`)
				i++
				inQuote = true
				continue
			}
			if next == closing || (paired && next == delim) {
				if inClass {
					// Inside [...], keep escapes before class metacharacters (-, ], ^, [, \).
					if next == '-' || next == ']' || next == '^' || next == '[' || next == '\\' {
						b.WriteByte('\\')
						b.WriteByte(next)
					} else {
						b.WriteByte(next)
					}
				} else {
					// Outside [...], keep escapes before regex metacharacters and (under /x)
					// before # and whitespace so an escaped delimiter never becomes a comment.
					if isRegexMeta(next) || (flagX && (next == '#' || isPCREWhitespace(next))) {
						b.WriteByte('\\')
						b.WriteByte(next)
					} else {
						b.WriteByte(next)
					}
				}
				i++
				continue
			}
			// Under /x, escaped whitespace or # outside [...] must become literal
			// in RE2 (RE2 rejects unknown escapes like `\ `, `\#` is fine or literal).
			if flagX && !inClass && (next == '#' || isPCREWhitespace(next)) {
				b.WriteByte(next)
				i++
				continue
			}
			b.WriteByte('\\')
			b.WriteByte(next)
			i++
			continue
		}

		if inClass {
			// Handle nested POSIX bracket expressions like [:alpha:], [.ch.], [=a=]
			// so their closing `]` does not prematurely end the character class.
			if c == '[' && i+1 < len(body) && (body[i+1] == ':' || body[i+1] == '.' || body[i+1] == '=') {
				tag := body[i+1]
				if end := strings.Index(body[i+2:], string([]byte{tag, ']'})); end >= 0 {
					b.WriteString(body[i : i+2+end+2])
					i = i + 2 + end + 1
					continue
				}
			}
			b.WriteByte(c)
			// In PCRE, a ']' immediately at the start of a class (`[]...]` or `[^]...]`)
			// is literal and does not close the class.
			isLiteralClose := (i == classStart+1) || (i == classStart+2 && body[classStart+1] == '^')
			if c == ']' && !isLiteralClose {
				inClass = false
			}
			continue
		}

		if c == '[' {
			inClass = true
			classStart = i
			b.WriteByte(c)
			continue
		}

		if flagX {
			if c == '#' {
				for i < len(body) && body[i] != '\n' {
					i++
				}
				continue
			}
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' {
				continue
			}
		}

		if c == '(' {
			parenDepth++
		} else if c == ')' && parenDepth > 0 {
			parenDepth--
		}

		if c == '$' && phpTrailingNewlineDollar {
			if parenDepth == 0 && isTerminalDollar(body, i+1, flagX) {
				b.WriteString(`(?:\n?\z)`)
				continue
			}
			return "", newSyntaxErrorWithCause(
				`Regexp passed to "matches" uses non-terminal '$' without /m or /D`,
				0, "", "", nil, ErrRegexUnsupported,
			)
		}

		b.WriteByte(c)
	}

	return b.String(), nil
}

func isTerminalDollar(body string, start int, flagX bool) bool {
	i := start
	for i < len(body) {
		c := body[i]
		if flagX {
			if c == '#' {
				for i < len(body) && body[i] != '\n' {
					i++
				}
				if i < len(body) {
					i++
				}
				continue
			}
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' {
				i++
				continue
			}
		}
		return c == '|'
	}
	return true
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

func isRegexMeta(c byte) bool {
	switch c {
	case '.', '+', '*', '?', '(', ')', '|', '[', ']', '{', '}', '^', '$', '\\':
		return true
	default:
		return false
	}
}

func isUnsupportedPCREError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "invalid or unsupported Perl syntax") ||
		strings.Contains(msg, "invalid escape sequence")
}
