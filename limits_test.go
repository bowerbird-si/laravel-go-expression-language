package expressionlanguage_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

func TestLimitsEnforcement(t *testing.T) {
	t.Parallel()

	t.Run("invalid_limits_rejected", func(t *testing.T) {
		t.Parallel()
		bad := el.DefaultLimits()
		bad.MaxSteps = -1
		if _, err := el.New(el.WithLimits(bad)); !errors.Is(err, el.ErrInvalidConfig) {
			t.Errorf("negative MaxSteps err = %v, want ErrInvalidConfig", err)
		}
		bad2 := el.DefaultLimits()
		bad2.MaxNestingDepth = 50000
		if _, err := el.New(el.WithLimits(bad2)); !errors.Is(err, el.ErrInvalidConfig) {
			t.Errorf("huge MaxNestingDepth err = %v, want ErrInvalidConfig", err)
		}
	})

	t.Run("max_expression_length", func(t *testing.T) {
		t.Parallel()
		lim := el.DefaultLimits()
		lim.MaxExpressionLength = 32
		engine, err := el.New(el.WithLimits(lim))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = engine.Evaluate(strings.Repeat("1 + ", 20)+"1", nil)
		if !errors.Is(err, el.ErrLimitExceeded) || !errors.Is(err, el.ErrSyntax) {
			t.Errorf("err = %v, want ErrLimitExceeded+ErrSyntax", err)
		}
	})

	t.Run("max_tokens", func(t *testing.T) {
		t.Parallel()
		lim := el.DefaultLimits()
		lim.MaxTokens = 10
		engine, err := el.New(el.WithLimits(lim))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = engine.Evaluate("1+1+1+1+1+1+1", nil)
		if !errors.Is(err, el.ErrLimitExceeded) {
			t.Errorf("err = %v, want ErrLimitExceeded", err)
		}
	})

	t.Run("max_nodes", func(t *testing.T) {
		t.Parallel()
		lim := el.DefaultLimits()
		lim.MaxNodes = 8
		engine, err := el.New(el.WithLimits(lim))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = engine.Evaluate("[1, 2, 3, 4, 5, 6]", nil)
		if !errors.Is(err, el.ErrLimitExceeded) {
			t.Errorf("err = %v, want ErrLimitExceeded", err)
		}
	})

	t.Run("max_steps", func(t *testing.T) {
		t.Parallel()
		lim := el.DefaultLimits()
		lim.MaxSteps = 15
		engine, err := el.New(el.WithLimits(lim))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = engine.Evaluate("1..50", nil)
		if !errors.Is(err, el.ErrLimitExceeded) {
			t.Errorf("err = %v, want ErrLimitExceeded", err)
		}
	})

	t.Run("max_range_length", func(t *testing.T) {
		t.Parallel()
		engine, err := el.New()
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = engine.Evaluate("0..1000000000", nil)
		if !errors.Is(err, el.ErrLimitExceeded) {
			t.Errorf("giant range err = %v, want ErrLimitExceeded", err)
		}
	})

	t.Run("max_string_length_and_memory", func(t *testing.T) {
		t.Parallel()
		lim := el.DefaultLimits()
		lim.MaxStringLength = 64
		lim.MaxMemoryBytes = 128
		engine, err := el.New(el.WithLimits(lim))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = engine.Evaluate(`s ~ s ~ s`, map[string]any{"s": strings.Repeat("a", 30)})
		if !errors.Is(err, el.ErrLimitExceeded) {
			t.Errorf("string concat limit err = %v, want ErrLimitExceeded", err)
		}
	})

	t.Run("max_regex_length_and_input", func(t *testing.T) {
		t.Parallel()
		lim := el.DefaultLimits()
		lim.MaxRegexLength = 16
		lim.MaxRegexInputBytes = 32
		engine, err := el.New(el.WithLimits(lim))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = engine.Evaluate(`"a" matches re`, map[string]any{"re": "/" + strings.Repeat("a", 30) + "/"})
		if !errors.Is(err, el.ErrLimitExceeded) {
			t.Errorf("regex length limit err = %v, want ErrLimitExceeded", err)
		}
		_, err = engine.Evaluate(`s matches "/a/"`, map[string]any{"s": strings.Repeat("a", 64)})
		if !errors.Is(err, el.ErrLimitExceeded) {
			t.Errorf("regex input limit err = %v, want ErrLimitExceeded", err)
		}
	})

	t.Run("context_cancellation", func(t *testing.T) {
		t.Parallel()
		engine, err := el.New()
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err = engine.EvaluateContext(ctx, "1 + 2", nil)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("canceled context err = %v, want context.Canceled", err)
		}
	})

	t.Run("min_charges_step_budget", func(t *testing.T) {
		t.Parallel()
		lim := el.DefaultLimits()
		lim.MaxSteps = 10
		engine, err := el.New(el.WithLimits(lim))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		items := make([]any, 50)
		for i := range items {
			items[i] = int64(i)
		}
		_, err = engine.Evaluate("min(items)", map[string]any{"items": items})
		if !errors.Is(err, el.ErrLimitExceeded) {
			t.Errorf("min(50 items) with MaxSteps=10 err = %v, want ErrLimitExceeded", err)
		}
	})
}
