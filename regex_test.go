package expressionlanguage_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

func TestMatchesRegexBehaviorAndSecurity(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	okCases := []struct {
		expr string
		vals map[string]any
		want int64
	}{
		{`"abc" matches "/^[a-z]+$/"`, nil, 1},
		{`"ABC" matches "/^[a-z]+$/"`, nil, 0},
		{`"ABC" matches "/^[a-z]+$/i"`, nil, 1},
		{`"a/b" matches "#a/b#"`, nil, 1},
		{`"a/b" matches "/a\\/b/"`, nil, 1},
		{`"hello" matches "{^hel+o$}"`, nil, 1},
		{`"a\nb" matches "/^b$/m"`, nil, 1},
		{`"a\nb" matches "/a.b/s"`, nil, 1},
		{`"a\nb" matches "/a.b/"`, nil, 0},
		{`"abc" matches "/ a b c # comment\n /x"`, nil, 1},
		{`"hello world" matches "/world/A"`, nil, 0},
		{`"world hello" matches "/world/A"`, nil, 1},
		{`null matches "/^$/"`, nil, 1},
		{`null matches "/[a-z]/"`, nil, 0},
	}

	for _, tc := range okCases {
		t.Run("ok/"+tc.expr, func(t *testing.T) {
			t.Parallel()
			got, err := engine.Evaluate(tc.expr, tc.vals)
			if err != nil {
				t.Fatalf("Evaluate(%q): %v", tc.expr, err)
			}
			if got != tc.want {
				t.Errorf("Evaluate(%q) = %#v, want %d", tc.expr, got, tc.want)
			}
		})
	}

	// Invalid PCRE syntax -> ErrSyntax.
	invalidPatterns := []string{
		"this is not a regexp",
		"",
		"/unclosed",
		"/abc/z",
		"\\abc\\",
		" /abc/",
	}
	for _, pat := range invalidPatterns {
		_, err := engine.Evaluate(`"abc" matches re`, map[string]any{"re": pat})
		if !errors.Is(err, el.ErrSyntax) {
			t.Errorf("pattern %q err = %v, want ErrSyntax", pat, err)
		}
	}

	// Unsupported PCRE backtracking features -> ErrRegexUnsupported + ErrSyntax.
	for _, pat := range []string{`/(a)\1/`, `/(?=foo)bar/`} {
		_, err := engine.Evaluate(`"aabar" matches re`, map[string]any{"re": pat})
		if !errors.Is(err, el.ErrSyntax) || !errors.Is(err, el.ErrRegexUnsupported) {
			t.Errorf("unsupported pattern %q err = %v, want ErrSyntax+ErrRegexUnsupported", pat, err)
		}
	}

	// Invalid UTF-8 subject with /u flag must fail closed with ErrRuntime.
	_, err = engine.Evaluate(`s matches "/[<>]/u"`, map[string]any{"s": "<script>\xff"})
	if !errors.Is(err, el.ErrRuntime) || !strings.Contains(err.Error(), "Malformed UTF-8") {
		t.Errorf("invalid UTF-8 /u err = %v, want ErrRuntime with Malformed UTF-8", err)
	}

	// ReDoS pattern that would catastrophically backtrack in PCRE completes in milliseconds in RE2.
	start := time.Now()
	got, err := engine.Evaluate(`s matches "/^(\\w+ ?)*<script/"`, map[string]any{"s": strings.Repeat("a ", 50) + "!"})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ReDoS pattern unexpected err: %v", err)
	}
	if got != int64(0) {
		t.Errorf("ReDoS pattern got %v, want 0", got)
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("ReDoS pattern took %v (expected linear time)", elapsed)
	}
}
