package laravelexpression

import (
	"context"
	"errors"
	"fmt"
	"slices"

	el "github.com/bowerbird-si/laravel-go-expression-language"
	laravel "go.laravel.com"
)

// Package installs the expression language [*Service] into a Laravel for Go
// application. Its zero value installs [DefaultConfig]. Register builds fresh
// immutable state per application, so one Package value can be shared across
// parallel tests.
type Package struct {
	configure []func(cfg *Config)
}

// New returns a [*Package] with optional configuration callbacks applied in
// order on top of [DefaultConfig]:
//
//	laravel.Options{
//		Packages: []laravel.Package{
//			laravelexpression.New(func(cfg *laravelexpression.Config) {
//				cfg.Limits.MaxSteps = 2000
//			}),
//		},
//	}
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

// Register validates configuration and installs [*Service] into app. Returning
// an error stops the application from starting with invalid limits, functions,
// or constant allow-list patterns.
func (p *Package) Register(app *laravel.Registrar) error {
	if app == nil {
		return errors.New("laravelexpression: registrar is nil")
	}

	cfg := DefaultConfig()
	if p != nil {
		for _, change := range p.configure {
			if change != nil {
				change(&cfg)
			}
		}
	}
	if cfg.Message == "" {
		cfg.Message = DefaultValidationMessage
	}

	engine, err := cfg.build()
	if err != nil {
		return fmt.Errorf("laravelexpression: %w", err)
	}

	// Lock the engine during boot so request handlers cannot mutate the shared
	// function registry concurrently.
	_ = engine.Lint("true", nil)

	svc := &Service{
		engine:  engine,
		message: cfg.Message,
		config:  cfg.Clone(),
	}
	app.Services(svc)
	return nil
}

// Service parses, lints, caches, and evaluates expressions using the
// application's configured [*el.ExpressionLanguage].
type Service struct {
	engine  *el.ExpressionLanguage
	message string
	config  Config
}

// Engine returns the application's locked, concurrency-safe [*el.ExpressionLanguage].
func (s *Service) Engine() *el.ExpressionLanguage {
	return s.engine
}

// Config returns a copy of the validated [Config] installed for this application.
func (s *Service) Config() Config {
	return s.config.Clone()
}

// Parse lexes and parses expr against names, using the engine's cache.
func (s *Service) Parse(expr string, names []string) (*el.ParsedExpression, error) {
	return s.engine.Parse(expr, names)
}

// ParseWithFlags lexes and parses expr with flags, using the engine's cache.
func (s *Service) ParseWithFlags(expr string, names []string, flags el.ParseFlags) (*el.ParsedExpression, error) {
	return s.engine.ParseWithFlags(expr, names, flags)
}

// Lint validates expr against names without caching or evaluating it.
func (s *Service) Lint(expr string, names []string) error {
	return s.engine.Lint(expr, names)
}

// LintWithFlags validates expr with flags without caching or evaluating it.
func (s *Service) LintWithFlags(expr string, names []string, flags el.ParseFlags) error {
	return s.engine.LintWithFlags(expr, names, flags)
}

// Evaluate parses (with caching) and evaluates expr with ctx and values.
func (s *Service) Evaluate(ctx context.Context, expr string, values map[string]any) (any, error) {
	return s.engine.EvaluateContext(ctx, expr, values)
}

// EvaluateParsed evaluates a pre-parsed [*el.ParsedExpression] with ctx and values.
func (s *Service) EvaluateParsed(ctx context.Context, parsed *el.ParsedExpression, values map[string]any) (any, error) {
	return s.engine.EvaluateParsedContext(ctx, parsed, values)
}

// From returns the application's registered [*Service]. Like [laravel.ServicesOf],
// it panics when ctx carries no application that registered [Package].
func From(ctx context.Context) *Service {
	return laravel.ServicesOf[*Service](ctx)
}

// ConfigFrom returns a copy of the application's validated [Config].
func ConfigFrom(ctx context.Context) Config {
	return From(ctx).Config()
}

// Parse parses expr using the application's [*Service].
func Parse(ctx context.Context, expr string, names []string) (*el.ParsedExpression, error) {
	return From(ctx).Parse(expr, names)
}

// Lint validates expr using the application's [*Service].
func Lint(ctx context.Context, expr string, names []string) error {
	return From(ctx).Lint(expr, names)
}

// Evaluate evaluates expr using the application's [*Service].
func Evaluate(ctx context.Context, expr string, values map[string]any) (any, error) {
	return From(ctx).Evaluate(ctx, expr, values)
}

// EvaluateParsed evaluates parsed using the application's [*Service].
func EvaluateParsed(ctx context.Context, parsed *el.ParsedExpression, values map[string]any) (any, error) {
	return From(ctx).EvaluateParsed(ctx, parsed, values)
}
