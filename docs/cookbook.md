# Cookbook

Complete, tested recipes for HTTP policy evaluation in Laravel for Go, pre-parsed pricing rules, allow-listed enums, and bounded user filters.

## 1. Policy preview endpoint in Laravel for Go

**Goal:** Validate a draft expression submitted in a JSON request body against allowed variables and preview its evaluation against a sample user and resource object. Keep actual authorization policies server-owned rather than accepting access rules from untrusted callers.

**Setup:** Register `laravelexpression.New(...)` in `laravel.Options.Packages` and use `laravelexpression.Rule("user", "resource")` on the form struct.

```go
type policyPreviewRequest struct {
	Expression string `json:"expression"`
}

func (f *policyPreviewRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Expression, rule.Required, laravelexpression.Rule("user", "resource")),
	)
}

func registerRoutes(r *routing.Router, _ *config.Config) {
	r.Post("/policies/preview", func(r *web.Request) *web.Response {
		var form policyPreviewRequest
		if err := r.ValidateInto(&form); err != nil {
			return web.Fail(err)
		}

		user := expressionlanguage.NewObject("User").
			WithProperty("id", 7).
			WithProperty("roles", []string{"editor"}).
			WithMethod("hasRole", func(_ context.Context, args []any) (any, error) {
				if len(args) != 1 {
					return false, nil
				}
				want, _ := args[0].(string)
				return want == "editor", nil
			})
		resource := expressionlanguage.NewObject("Document").
			WithProperty("owner_id", 7).
			WithProperty("published", true)

		matched, err := laravelexpression.Evaluate(r, form.Expression, map[string]any{
			"user":     user,
			"resource": resource,
		})
		if err != nil {
			return web.JSON(map[string]any{"error": "Expression evaluation failed."}).WithStatus(http.StatusBadRequest)
		}
		return web.JSON(map[string]any{"matched": matched})
	})
}
```

**How it works and pitfalls:** `ValidateInto` rejects unknown variables (except under `??`, which intentionally falls back to the right-hand side), unregistered functions, and nesting overflows with HTTP 422 before evaluation runs. Exposing `user` and `resource` through `NewObject` ensures callers can read only the properties and methods you explicitly attach, and returning a generic error message prevents leaking internal runtime details.

## 2. Pre-parsed discount rules with a custom function

**Goal:** Parse a rule once at startup or cache load and evaluate the immutable `*ParsedExpression` across concurrent orders.

```go
engine, err := expressionlanguage.New(
	expressionlanguage.WithFunction(expressionlanguage.NewFunction("starts_with_prefix", func(
		_ context.Context, _ map[string]any, args []any,
	) (any, error) {
		if len(args) != 2 {
			return nil, errors.New("expected 2 arguments")
		}
		s, _ := args[0].(string)
		prefix, _ := args[1].(string)
		return strings.HasPrefix(s, prefix), nil
	})),
)
if err != nil {
	return err
}

parsed, err := engine.Parse(
	`order.total >= 100 and (order.coupon starts with "VIP" or order.items_count >= 5) ? 0.15 : 0.0`,
	[]string{"order"},
)
if err != nil {
	return err
}

order := expressionlanguage.NewObject("Order").
	WithProperty("total", 140).
	WithProperty("coupon", "VIP2026").
	WithProperty("items_count", 2)

discount, err := engine.EvaluateParsed(parsed, map[string]any{"order": order})
// discount == 0.15
```

**How it works and pitfalls:** `*ParsedExpression` holds an immutable AST. You can store it globally and call `EvaluateParsed` from many goroutines without copying or locking.

## 3. Allow-listed constants and backed enums

**Goal:** Expose selected application constants and enum cases through `constant()` and `enum()` without opening arbitrary names.

```go
constants := map[string]any{
	`App\OrderStatus::Paid`:     expressionlanguage.NewBackedEnumCase(`App\OrderStatus`, "Paid", "paid"),
	`App\OrderStatus::Refunded`: expressionlanguage.NewBackedEnumCase(`App\OrderStatus`, "Refunded", "refunded"),
	`App\Limits::MAX_RETRIES`:   int64(3),
}
provider, err := expressionlanguage.NewConstantFunctionProvider(constants, []string{
	`App\OrderStatus::*`,
	`App\Limits::MAX_*`,
})
if err != nil {
	return err
}

engine, err := expressionlanguage.New(expressionlanguage.WithProvider(provider))
if err != nil {
	return err
}

ok, err := engine.Evaluate(
	`status == enum("App\\OrderStatus::Paid").value and retries < constant("App\\Limits::MAX_RETRIES")`,
	map[string]any{"status": "paid", "retries": 2},
)
// ok == true
```

**How it works and pitfalls:** Remember to double backslashes inside double-quoted expression strings (`"App\\OrderStatus::Paid"`). Passing a bare class name like `"App\\OrderStatus"` without `::*` returns `ErrInvalidConfig`.

## 4. Tightly bounded user-authored filter expressions

**Goal:** Restrict untrusted user filters with tighter limits and a request context deadline.

```go
limits := expressionlanguage.DefaultLimits()
limits.MaxExpressionLength = 1024
limits.MaxNestingDepth = 32
limits.MaxSteps = 500
limits.MaxRangeLength = 100
limits.MaxMemoryBytes = 64 * 1024

engine, err := expressionlanguage.New(expressionlanguage.WithLimits(limits))
if err != nil {
	return err
}

ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
defer cancel()

matched, err := engine.EvaluateContext(ctx, `tags contains "go" and score in 50..100`, map[string]any{
	"tags":  "go,laravel",
	"score": 85,
})
// matched == true; abusive ranges like `score in 1..1000000` return ErrLimitExceeded
```

**How it works and pitfalls:** `EvaluateContext` checks `ctx.Err()` on every evaluation step and enforces `MaxRangeLength`, `MaxMemoryBytes`, and `MaxSteps` before large allocations occur.
