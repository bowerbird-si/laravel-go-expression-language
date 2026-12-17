# Getting started

Install the Go module, evaluate a standalone expression with explicit object properties, and wire the Laravel for Go adapter package.

## Prerequisites

- Go 1.27 or newer
- For Laravel integration: `go.laravel.com` v0.4.0

## Install

```shellscript
go get github.com/bowerbird-si/laravel-go-expression-language
```

The root `expressionlanguage` package imports only the Go standard library (and never imports `reflect`). Import `laravelexpression` only when integrating with a Laravel for Go application.

## Evaluate a standalone expression

Construct an engine with `expressionlanguage.New()`, expose properties explicitly via `NewObject` (or your own `PropertyResolver`), and call `Evaluate`:

```go
package main

import (
	"fmt"

	expressionlanguage "github.com/bowerbird-si/laravel-go-expression-language"
)

func main() {
	el, err := expressionlanguage.New()
	if err != nil {
		panic(err)
	}

	user := expressionlanguage.NewObject("User").
		WithProperty("role", "admin").
		WithProperty("score", 42)

	result, err := el.Evaluate(
		`user.role in ["admin", "editor"] and user.score >= 40`,
		map[string]any{"user": user},
	)
	if err != nil {
		panic(err)
	}

	fmt.Println(result) // true
}
```

## Register the Laravel for Go adapter

Register `laravelexpression.New(...)` in `laravel.Options.Packages` to install a locked, concurrency-safe `*laravelexpression.Service` on the application container:

```go
opts := laravel.Options{
	Packages: []laravel.Package{
		laravelexpression.New(func(cfg *laravelexpression.Config) {
			cfg.Limits.MaxSteps = 2000
		}),
	},
}
```

Inside any HTTP handler or job carrying the application context, call `laravelexpression.Evaluate(r, expr, values)` or attach `laravelexpression.Rule("user", "resource")` to form validation rules.

## Next

- [Syntax and operators](syntax-and-operators.md) for the full expression grammar.
- [Functions, values, and caching](functions-and-values.md) to register functions and expose Go types.
- [Cookbook](cookbook.md) for complete HTTP and rule-engine recipes.
- [Security](security.md) before evaluating user-supplied expressions.
