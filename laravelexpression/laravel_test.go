package laravelexpression_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	el "github.com/bowerbird-si/laravel-go-expression-language"
	"github.com/bowerbird-si/laravel-go-expression-language/laravelexpression"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type expressionForm struct {
	Rule string `json:"rule"`
}

func (f *expressionForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Rule, rule.Required, laravelexpression.Rule("amount", "tier")),
	)
}

func TestPackageRegistrationAndEvaluation(t *testing.T) {
	t.Parallel()

	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			laravelexpression.New(func(cfg *laravelexpression.Config) {
				cfg.Limits.MaxSteps = 1000
				cfg.Functions = []el.Function{
					el.NewFunction("lower", func(_ context.Context, _ map[string]any, args []any) (any, error) {
						if len(args) != 1 {
							return nil, errors.New("expected 1 arg")
						}
						s, _ := args[0].(string)
						return strings.ToLower(s), nil
					}),
				}
				cfg.Constants = map[string]any{
					"APP_TIER_PRO": "pro",
				}
				cfg.AllowedConstants = []string{"APP_TIER_*"}
			}),
		},
		Routes: laravel.Routes{
			API: func(r *routing.Router, _ *config.Config) {
				r.Post("/eval", func(r *web.Request) *web.Response {
					var form expressionForm
					if err := r.ValidateInto(&form); err != nil {
						return web.Fail(err)
					}
					res, err := laravelexpression.Evaluate(r, form.Rule, map[string]any{
						"amount": 150,
						"tier":   "PRO",
					})
					if err != nil {
						return web.JSON(map[string]any{"error": err.Error()}).WithStatus(http.StatusBadRequest)
					}
					return web.JSON(map[string]any{"matched": res})
				})
			},
		},
	})

	// Valid expression using registered custom function + allow-listed constant.
	resp := client.PostJSON("/api/eval", map[string]any{
		"rule": `amount >= 100 and lower(tier) == constant("APP_TIER_PRO")`,
	})
	resp.AssertStatus(http.StatusOK)
	resp.AssertJSONPath("matched", true)

	// Unknown variable rejected by validation rule (HTTP 422).
	resp2 := client.PostJSON("/api/eval", map[string]any{
		"rule": `unknown_var > 10`,
	})
	resp2.AssertStatus(http.StatusUnprocessableEntity)

	// Unregistered function rejected by validation rule (HTTP 422).
	resp3 := client.PostJSON("/api/eval", map[string]any{
		"rule": `exec("id")`,
	})
	resp3.AssertStatus(http.StatusUnprocessableEntity)

	// Direct context helpers work on client.Context().
	ctx := client.Context()
	parsed, err := laravelexpression.Parse(ctx, `amount * 2`, []string{"amount"})
	if err != nil {
		t.Fatalf("Parse(): %v", err)
	}
	got, err := laravelexpression.EvaluateParsed(ctx, parsed, map[string]any{"amount": 21})
	if err != nil || got != int64(42) {
		t.Errorf("EvaluateParsed() = (%#v, %v), want (42, nil)", got, err)
	}
	if err := laravelexpression.Lint(ctx, `amount > 0`, []string{"amount"}); err != nil {
		t.Errorf("Lint(): %v", err)
	}
	if cfg := laravelexpression.ConfigFrom(ctx); cfg.Limits.MaxSteps != 1000 {
		t.Errorf("ConfigFrom MaxSteps = %d, want 1000", cfg.Limits.MaxSteps)
	}
}

func TestConfigValidationAndNilRegistrar(t *testing.T) {
	t.Parallel()

	var pkg laravelexpression.Package
	if err := pkg.Register(nil); err == nil {
		t.Fatal("expected error for nil registrar")
	}

	cfg := laravelexpression.DefaultConfig()
	cfg.Limits.MaxSteps = -5
	if err := cfg.Validate(); !errors.Is(err, el.ErrInvalidConfig) {
		t.Errorf("invalid limits Validate() = %v, want ErrInvalidConfig", err)
	}

	cfg2 := laravelexpression.DefaultConfig()
	cfg2.Constants = map[string]any{`App\Roles::ADMIN`: "admin"}
	cfg2.AllowedConstants = []string{`App\Roles`}
	if err := cfg2.Validate(); !errors.Is(err, el.ErrInvalidConfig) {
		t.Errorf("bare class constant Validate() = %v, want ErrInvalidConfig", err)
	}
}

func TestValidationRuleStandaloneWithEngine(t *testing.T) {
	t.Parallel()

	engine, err := el.New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	r := laravelexpression.Rule("price").
		WithEngine(engine).
		Message(":attribute is not a valid pricing expression.")

	if err := r.Validate(context.Background(), validation.Field{Path: "expr", Present: true, Value: "price > 10"}); err != nil {
		t.Errorf("valid expr failed: %v", err)
	}
	if err := r.Validate(context.Background(), validation.Field{Path: "expr", Present: true, Value: "price >"}); err == nil {
		t.Errorf("invalid expr passed unexpectedly")
	}
	if err := r.Validate(context.Background(), validation.Field{Path: "expr", Present: true, Value: 123}); err == nil {
		t.Errorf("non-string value passed unexpectedly")
	}
	if err := r.Validate(context.Background(), validation.Field{Path: "expr", Present: false}); err != nil {
		t.Errorf("absent field failed: %v", err)
	}

	tightLimits := el.DefaultLimits()
	tightLimits.MaxExpressionLength = 16
	tightEngine, err := el.New(el.WithLimits(tightLimits))
	if err != nil {
		t.Fatalf("New tightEngine: %v", err)
	}
	tightRule := laravelexpression.Rule("price").WithEngine(tightEngine)
	if err := tightRule.Validate(context.Background(), validation.Field{Path: "expr", Present: true, Value: strings.Repeat(" ", 64)}); err == nil {
		t.Errorf("oversized all-whitespace input passed unexpectedly")
	}
}
