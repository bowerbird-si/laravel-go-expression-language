// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// Sentinel errors returned by the expression language engine.
// Callers should test for these categories with [errors.Is].
var (
	// ErrSyntax reports a lexing, parsing, linting, or invalid-regex error.
	//
	// PHP equivalent: Symfony\Component\ExpressionLanguage\SyntaxError.
	ErrSyntax = errors.New("expressionlanguage: syntax error")

	// ErrRuntime reports an evaluation-time error such as accessing a property
	// on a non-object, calling an unknown method, or a denied constant.
	//
	// PHP equivalent: Symfony\Component\ExpressionLanguage\Exception\RuntimeException.
	ErrRuntime = errors.New("expressionlanguage: runtime error")

	// ErrDivisionByZero reports division or modulo by zero during evaluation.
	//
	// PHP equivalent: Symfony\Component\ExpressionLanguage\Exception\DivisionByZeroError.
	ErrDivisionByZero = errors.New("expressionlanguage: division by zero")

	// ErrType reports a type mismatch during evaluation, such as passing a
	// non-array to "in" or resolving a non-enum constant through enum().
	//
	// PHP equivalent: Symfony\Component\ExpressionLanguage\Exception\TypeError.
	ErrType = errors.New("expressionlanguage: type error")

	// ErrLocked reports an attempt to register functions or providers after
	// Parse, Lint, or Evaluate has already locked the parser.
	//
	// PHP equivalent: Symfony\Component\ExpressionLanguage\Exception\LogicException.
	ErrLocked = errors.New("expressionlanguage: cannot register functions after parsing or evaluating")

	// ErrLimitExceeded reports that an expression exceeded a configured
	// resource bound (expression length, token count, AST nodes, nesting depth,
	// evaluation steps, memory budget, range length, string length, or regex bounds).
	ErrLimitExceeded = errors.New("expressionlanguage: limit exceeded")

	// ErrInvalidConfig reports invalid engine configuration such as out-of-range
	// limits or an invalid constant allow-list pattern.
	//
	// PHP equivalent: Symfony\Component\ExpressionLanguage\Exception\InvalidArgumentException.
	ErrInvalidConfig = errors.New("expressionlanguage: invalid configuration")

	// ErrRegexUnsupported reports a PCRE construct (such as backreferences or
	// lookarounds) rejected by the linear-time RE2 engine.
	ErrRegexUnsupported = errors.New("expressionlanguage: unsupported regex construct")
)

// SyntaxError describes a syntax, linting, or regex validation error at a
// specific 1-based (or 0-based for unclosed brackets/comments, matching PHP)
// byte cursor in an expression.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\SyntaxError.
type SyntaxError struct {
	// Message is the formatted Symfony-compatible error message.
	Message string
	// RawMessage is the unformatted base error message.
	RawMessage string
	// Cursor is the byte offset reported by the lexer or parser.
	Cursor int
	// Expression is the source expression, when available.
	Expression string
	// Suggestion is the closest matching variable or function name when a
	// Levenshtein distance < 3 match was found.
	Suggestion string
	// Cause is an optional extra sentinel (such as [ErrLimitExceeded] or
	// [ErrRegexUnsupported]) that [errors.Is] also matches.
	Cause error
}

// NewSyntaxError constructs a [*SyntaxError] using Symfony's message format
// and optional Levenshtein suggestion ("Did you mean ...?").
func NewSyntaxError(message string, cursor int, expression string, subject string, proposals []string) *SyntaxError {
	return newSyntaxErrorWithCause(message, cursor, expression, subject, proposals, nil)
}

func newSyntaxErrorWithCause(message string, cursor int, expression string, subject string, proposals []string, cause error) *SyntaxError {
	base := strings.TrimRight(message, ".")
	formatted := fmt.Sprintf("%s around position %d", base, cursor)
	if expression != "" {
		formatted = fmt.Sprintf("%s for expression `%s`", formatted, expression)
	}
	formatted += "."

	suggestion := ""
	if subject != "" && len(proposals) > 0 && len(subject) <= 255 {
		minScore := math.MaxInt
		guess := ""
		const maxSuggestionCandidates = 64
		checked := 0
		for _, proposal := range proposals {
			if checked >= maxSuggestionCandidates {
				break
			}
			checked++
			if len(proposal) > 255 {
				continue
			}
			diff := len(subject) - len(proposal)
			if diff < -2 || diff > 2 {
				continue
			}
			d := levenshteinBytes(subject, proposal)
			if d < minScore {
				minScore = d
				guess = proposal
			}
		}
		if guess != "" && minScore < 3 {
			suggestion = guess
			formatted += fmt.Sprintf(` Did you mean "%s"?`, guess)
		}
	}

	return &SyntaxError{
		Message:    formatted,
		RawMessage: message,
		Cursor:     cursor,
		Expression: expression,
		Suggestion: suggestion,
		Cause:      cause,
	}
}

// Error returns the formatted error message.
func (e *SyntaxError) Error() string {
	return e.Message
}

// Unwrap allows [errors.Is] to match [ErrSyntax] and any additional sentinel cause.
func (e *SyntaxError) Unwrap() []error {
	if e.Cause != nil {
		return []error{ErrSyntax, e.Cause}
	}
	return []error{ErrSyntax}
}

// RuntimeError describes an evaluation-time error carrying a sentinel kind
// (such as [ErrRuntime], [ErrDivisionByZero], [ErrType], or [ErrLimitExceeded]).
type RuntimeError struct {
	// Kind is the primary sentinel error category.
	Kind error
	// Message is the human-readable error message.
	Message string
	// Cause is an optional underlying error.
	Cause error
}

// Error returns the error message.
func (e *RuntimeError) Error() string {
	return e.Message
}

// Unwrap allows [errors.Is] and [errors.As] to inspect Kind and Cause.
func (e *RuntimeError) Unwrap() []error {
	if e.Cause != nil {
		return []error{e.Kind, e.Cause}
	}
	return []error{e.Kind}
}

func newRuntimeError(kind error, format string, args ...any) *RuntimeError {
	return &RuntimeError{
		Kind:    kind,
		Message: fmt.Sprintf(format, args...),
	}
}

// truncateDiagnostic caps untrusted runtime values interpolated into error
// messages so huge inputs cannot amplify error allocations or flood logs.
func truncateDiagnostic(s string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = 64
	}
	if len(s) <= maxBytes {
		return s
	}
	return s[:maxBytes] + "..."
}

// levenshteinBytes computes byte-level Levenshtein distance matching PHP's
// levenshtein() function, capped safely for long inputs.
func levenshteinBytes(a, b string) int {
	// Match PHP's 255-byte limit guard to avoid quadratic blowup on long names.
	if len(a) > 255 || len(b) > 255 {
		return math.MaxInt
	}
	if a == b {
		return 0
	}
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}
