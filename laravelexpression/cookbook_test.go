package laravelexpression_test

import (
	"context"
	"net/http"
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

type accessPolicyRequest struct {
	Expression string `json:"expression"`
}

func (f *accessPolicyRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Expression, rule.Required, laravelexpression.Rule("user", "resource")),
	)
}

// TestCookbookAccessPolicyEndpoint backs the HTTP policy evaluation recipe in docs/cookbook.md.
func TestCookbookAccessPolicyEndpoint(t *testing.T) {
	t.Parallel()

	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			laravelexpression.New(func(cfg *laravelexpression.Config) {
				cfg.Limits.MaxNestingDepth = 64
				cfg.Limits.MaxSteps = 1000
			}),
		},
		Routes: laravel.Routes{
			API: func(r *routing.Router, _ *config.Config) {
				r.Post("/policies/check", func(r *web.Request) *web.Response {
					var form accessPolicyRequest
					if err := r.ValidateInto(&form); err != nil {
						return web.Fail(err)
					}

					user := el.NewObject("User").
						WithProperty("id", 7).
						WithProperty("roles", []string{"editor"}).
						WithMethod("hasRole", func(_ context.Context, args []any) (any, error) {
							if len(args) != 1 {
								return false, nil
							}
							want, _ := args[0].(string)
							return want == "editor", nil
						})
					resource := el.NewObject("Document").
						WithProperty("owner_id", 7).
						WithProperty("published", true)

					allowed, err := laravelexpression.Evaluate(r, form.Expression, map[string]any{
						"user":     user,
						"resource": resource,
					})
					if err != nil {
						return web.JSON(map[string]any{"error": err.Error()}).WithStatus(http.StatusBadRequest)
					}
					return web.JSON(map[string]any{"allowed": allowed})
				})
			},
		},
	})

	resp := client.PostJSON("/api/policies/check", map[string]any{
		"expression": `user.hasRole("editor") and (resource.published or resource.owner_id == user.id)`,
	})
	resp.AssertStatus(http.StatusOK)
	resp.AssertJSONPath("allowed", true)
}
