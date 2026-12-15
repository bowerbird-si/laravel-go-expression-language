package expressionlanguage

import "fmt"

// Default resource bounds enforced on untrusted expressions.
const (
	// DefaultMaxExpressionLength caps the input expression size in bytes (64 KiB).
	DefaultMaxExpressionLength = 64 * 1024

	// DefaultMaxTokens caps the number of lexer tokens produced for one expression.
	DefaultMaxTokens = 8192

	// DefaultMaxNestingDepth caps parser recursion and AST depth.
	// Matches Symfony's Parser::MAX_NESTING_LEVEL (256).
	DefaultMaxNestingDepth = 256

	// DefaultMaxNodes caps the total number of AST nodes in one parsed expression.
	DefaultMaxNodes = 4096

	// DefaultMaxSteps caps the number of evaluation steps per Evaluate call.
	DefaultMaxSteps = 10000

	// DefaultMaxMemoryBytes caps cumulative transient bytes allocated during a
	// single evaluation (1 MiB).
	DefaultMaxMemoryBytes = 1024 * 1024

	// DefaultMaxRangeLength caps the number of elements produced by the ".." operator.
	DefaultMaxRangeLength = 10000

	// DefaultMaxStringLength caps the byte length of any single string produced
	// during evaluation (256 KiB).
	DefaultMaxStringLength = 256 * 1024

	// DefaultMaxRegexLength caps the byte length of a PCRE pattern passed to "matches".
	DefaultMaxRegexLength = 4096

	// DefaultMaxRegexInputBytes caps the byte length of the subject string
	// matched by "matches" (1 MiB).
	DefaultMaxRegexInputBytes = 1024 * 1024

	// DefaultMaxCacheEntries caps the in-memory parsed-expression LRU cache.
	// Matches Symfony's ExpressionLanguage::MAX_PARSED_EXPRESSIONS (1024).
	DefaultMaxCacheEntries = 1024

	// DefaultMaxRegexCacheEntries caps the in-memory compiled-regex LRU cache.
	DefaultMaxRegexCacheEntries = 256
)

// Hard upper bounds accepted by [Limits.Validate] so misconfiguration cannot
// disable resource protection or overflow 32-bit platforms.
const (
	maxAllowedExpressionLength = 16 * 1024 * 1024
	maxAllowedTokens           = 1_000_000
	maxAllowedNestingDepth     = 1024
	maxAllowedNodes            = 1_000_000
	maxAllowedSteps            = 10_000_000
	maxAllowedMemoryBytes      = 64 * 1024 * 1024
	maxAllowedRangeLength      = 1_000_000
	maxAllowedStringLength     = 16 * 1024 * 1024
	maxAllowedRegexLength      = 64 * 1024
	maxAllowedRegexInputBytes  = 16 * 1024 * 1024
	maxAllowedCacheEntries     = 65536
)

// Limits bounds CPU, stack depth, memory, and regex cost when lexing,
// parsing, linting, caching, and evaluating expressions.
//
// Zero fields in a [Limits] value passed to [WithLimits] fall back to
// [DefaultLimits] when normalized, while negative values or values exceeding
// safe maxima fail validation with [ErrInvalidConfig].
type Limits struct {
	MaxExpressionLength  int
	MaxTokens            int
	MaxNestingDepth      int
	MaxNodes             int
	MaxSteps             int
	MaxMemoryBytes       int
	MaxRangeLength       int
	MaxStringLength      int
	MaxRegexLength       int
	MaxRegexInputBytes   int
	MaxCacheEntries      int
	MaxRegexCacheEntries int
}

// DefaultLimits returns the default security limits enforced by [New].
func DefaultLimits() Limits {
	return Limits{
		MaxExpressionLength:  DefaultMaxExpressionLength,
		MaxTokens:            DefaultMaxTokens,
		MaxNestingDepth:      DefaultMaxNestingDepth,
		MaxNodes:             DefaultMaxNodes,
		MaxSteps:             DefaultMaxSteps,
		MaxMemoryBytes:       DefaultMaxMemoryBytes,
		MaxRangeLength:       DefaultMaxRangeLength,
		MaxStringLength:      DefaultMaxStringLength,
		MaxRegexLength:       DefaultMaxRegexLength,
		MaxRegexInputBytes:   DefaultMaxRegexInputBytes,
		MaxCacheEntries:      DefaultMaxCacheEntries,
		MaxRegexCacheEntries: DefaultMaxRegexCacheEntries,
	}
}

// normalize fills zero fields with defaults and validates every bound.
func (l Limits) normalize() (Limits, error) {
	d := DefaultLimits()
	if l.MaxExpressionLength == 0 {
		l.MaxExpressionLength = d.MaxExpressionLength
	}
	if l.MaxTokens == 0 {
		l.MaxTokens = d.MaxTokens
	}
	if l.MaxNestingDepth == 0 {
		l.MaxNestingDepth = d.MaxNestingDepth
	}
	if l.MaxNodes == 0 {
		l.MaxNodes = d.MaxNodes
	}
	if l.MaxSteps == 0 {
		l.MaxSteps = d.MaxSteps
	}
	if l.MaxMemoryBytes == 0 {
		l.MaxMemoryBytes = d.MaxMemoryBytes
	}
	if l.MaxRangeLength == 0 {
		l.MaxRangeLength = d.MaxRangeLength
	}
	if l.MaxStringLength == 0 {
		l.MaxStringLength = d.MaxStringLength
	}
	if l.MaxRegexLength == 0 {
		l.MaxRegexLength = d.MaxRegexLength
	}
	if l.MaxRegexInputBytes == 0 {
		l.MaxRegexInputBytes = d.MaxRegexInputBytes
	}
	if l.MaxCacheEntries == 0 {
		l.MaxCacheEntries = d.MaxCacheEntries
	}
	if l.MaxRegexCacheEntries == 0 {
		l.MaxRegexCacheEntries = d.MaxRegexCacheEntries
	}
	if err := l.Validate(); err != nil {
		return Limits{}, err
	}
	return l, nil
}

// Validate checks that every field of l is positive and within safe maxima.
func (l Limits) Validate() error {
	checks := []struct {
		name string
		val  int
		max  int
	}{
		{"MaxExpressionLength", l.MaxExpressionLength, maxAllowedExpressionLength},
		{"MaxTokens", l.MaxTokens, maxAllowedTokens},
		{"MaxNestingDepth", l.MaxNestingDepth, maxAllowedNestingDepth},
		{"MaxNodes", l.MaxNodes, maxAllowedNodes},
		{"MaxSteps", l.MaxSteps, maxAllowedSteps},
		{"MaxMemoryBytes", l.MaxMemoryBytes, maxAllowedMemoryBytes},
		{"MaxRangeLength", l.MaxRangeLength, maxAllowedRangeLength},
		{"MaxStringLength", l.MaxStringLength, maxAllowedStringLength},
		{"MaxRegexLength", l.MaxRegexLength, maxAllowedRegexLength},
		{"MaxRegexInputBytes", l.MaxRegexInputBytes, maxAllowedRegexInputBytes},
		{"MaxCacheEntries", l.MaxCacheEntries, maxAllowedCacheEntries},
		{"MaxRegexCacheEntries", l.MaxRegexCacheEntries, maxAllowedCacheEntries},
	}
	for _, c := range checks {
		if c.val < 1 || c.val > c.max {
			return fmt.Errorf("%w: %s (%d) must be in [1, %d]", ErrInvalidConfig, c.name, c.val, c.max)
		}
	}
	return nil
}
