package expressionlanguage_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

// TestCookbookPricingRules backs the discount/pricing rule recipe in docs/cookbook.md.
func TestCookbookPricingRules(t *testing.T) {
	t.Parallel()

	engine, err := el.New(
		el.WithFunction(el.NewFunction("starts_with_prefix", func(_ context.Context, _ map[string]any, args []any) (any, error) {
			if len(args) != 2 {
				return nil, errors.New("expected 2 arguments")
			}
			s, _ := args[0].(string)
			prefix, _ := args[1].(string)
			return strings.HasPrefix(s, prefix), nil
		})),
	)
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	parsed, err := engine.Parse(
		`order.total >= 100 and (order.coupon starts with "VIP" or order.items_count >= 5) ? 0.15 : 0.0`,
		[]string{"order"},
	)
	if err != nil {
		t.Fatalf("Parse(): %v", err)
	}

	order := el.NewObject("Order").
		WithProperty("total", 140).
		WithProperty("coupon", "VIP2026").
		WithProperty("items_count", 2)

	discount, err := engine.EvaluateParsed(parsed, map[string]any{"order": order})
	if err != nil {
		t.Fatalf("EvaluateParsed(): %v", err)
	}
	if discount != 0.15 {
		t.Fatalf("discount = %#v, want 0.15", discount)
	}
}

// TestCookbookAllowListedConstantsAndEnums backs the ConstantFunctionProvider recipe in docs/cookbook.md.
func TestCookbookAllowListedConstantsAndEnums(t *testing.T) {
	t.Parallel()

	constants := map[string]any{
		`App\OrderStatus::Paid`:     el.NewBackedEnumCase(`App\OrderStatus`, "Paid", "paid"),
		`App\OrderStatus::Refunded`: el.NewBackedEnumCase(`App\OrderStatus`, "Refunded", "refunded"),
		`App\Limits::MAX_RETRIES`:   int64(3),
	}
	provider, err := el.NewConstantFunctionProvider(constants, []string{
		`App\OrderStatus::*`,
		`App\Limits::MAX_*`,
	})
	if err != nil {
		t.Fatalf("NewConstantFunctionProvider(): %v", err)
	}

	engine, err := el.New(el.WithProvider(provider))
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	ok, err := engine.Evaluate(
		`status == enum("App\\OrderStatus::Paid").value and retries < constant("App\\Limits::MAX_RETRIES")`,
		map[string]any{
			"status":  "paid",
			"retries": 2,
		},
	)
	if err != nil {
		t.Fatalf("Evaluate(): %v", err)
	}
	if ok != true {
		t.Fatalf("got %#v, want true", ok)
	}
}

// TestCookbookUntrustedUserFilter backs the bounded untrusted-filter recipe in docs/cookbook.md.
func TestCookbookUntrustedUserFilter(t *testing.T) {
	t.Parallel()

	limits := el.DefaultLimits()
	limits.MaxExpressionLength = 1024
	limits.MaxNestingDepth = 32
	limits.MaxSteps = 500
	limits.MaxRangeLength = 100
	limits.MaxMemoryBytes = 64 * 1024

	engine, err := el.New(el.WithLimits(limits))
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	// Safe user filter passes.
	matched, err := engine.EvaluateContext(ctx, `tags contains "go" and score in 50..100`, map[string]any{
		"tags":  "go,laravel",
		"score": 85,
	})
	if err != nil || matched != true {
		t.Fatalf("safe filter = (%#v, %v), want (true, nil)", matched, err)
	}

	// Abusive range fails fast with ErrLimitExceeded.
	_, err = engine.EvaluateContext(ctx, `score in 1..1000000`, map[string]any{"score": 1})
	if !errors.Is(err, el.ErrLimitExceeded) {
		t.Fatalf("abusive range err = %v, want ErrLimitExceeded", err)
	}
}
