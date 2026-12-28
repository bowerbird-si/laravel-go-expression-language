# laravel-go-expression-language

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-expression-language/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-expression-language/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-expression-language) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-expression-language/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%20252%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
<!-- /kit:badges -->

Go port of [`symfony/expression-language`](https://github.com/symfony/expression-language): parse, lint, cache, and evaluate expressions with custom functions and bounded execution. Community package, not affiliated with Laravel.

It aims to produce the same output as the PHP package on Laravel for Go, and is tested against fixtures
that PHP itself generates.

**Status:** alpha (`v0.1.0`). APIs may change in minor releases before `v1.0.0`.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-expression-language
```

```go
package expressionlanguage_test

import (
	"fmt"

	expressionlanguage "github.com/bowerbird-si/laravel-go-expression-language"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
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

	fmt.Println(result)
	// Output: true
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles it, and runs it when it has an `// Output:` line.

## PHP parity

<!-- kit:parity -->
Follows [symfony/expression-language](https://github.com/symfony/expression-language) 8.2.1 (commit `74b50338bb8c`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 36 | 31 | 5 | 0 | 252 | 2026-12-15 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-expression-language/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- **No `compile()` or `Compiler`:** PHP's `compile()` emits executable PHP source code, which has no meaning in Go. Use `Parse` to build a cached, immutable `*ParsedExpression` and `Lint` to check syntax.
- **No `CompiledExpressionLanguage` or `dumpCompiled()`:** Generating and requiring PHP files of static methods has no Go equivalent. Pre-parse expressions at startup and reuse `*ParsedExpression` values concurrently.
- **No `SerializedParsedExpression`:** PHP's `SerializedParsedExpression` calls `unserialize()` on serialized AST objects. Go caches immutable `*ParsedExpression` values in memory via the LRU or custom `Cache` interface without arbitrary deserialization.
- **No `ExpressionFunction::fromPhp()`:** Go has no runtime lookup of global functions by name. Register explicit Go callbacks with `NewFunction`, `Register`, or `Provider`.
- **No default unrestricted `constant()` or `enum()`:** Deprecated in Symfony 8.2. Register `NewConstantFunctionProvider(values, allowedPatterns)` to opt in with explicit values and allow-list patterns.
- **Reflection-free object exposure:** Core code never imports `reflect`. Expose properties and methods explicitly via `*Object`, `PropertyResolver`, or `MethodInvoker`.
- **Linear-time regexes and resource limits:** `matches` uses Go's RE2 engine (rejecting backreferences and lookarounds, operating on UTF-8 runes even without `/u`, and bounding compiled program size) and default `Limits` cap expression size, nesting depth, evaluation steps, ranges, strings, engine allocations, and regex input.
- **Strict numeric-string coercion and ordered hashes:** Arithmetic rejects strings with trailing non-numeric text (returning `ErrType` instead of PHP's warning + leading-number coercion). Associative hash literals return `*OrderedMap` to preserve PHP key order.

See [Migrating from PHP](docs/migrating-from-php.md) for side-by-side examples and replacements.

## Installation and configuration

Install the module with `go get github.com/bowerbird-si/laravel-go-expression-language`. The root `expressionlanguage` package uses only the Go standard library; import `laravelexpression` and register `laravelexpression.New(...)` in `laravel.Options.Packages` for Laravel for Go integration and form validation (`laravelexpression.Rule(...)`).

See the [guide](docs/index.md) for configuration, cookbook recipes, troubleshooting, and security notes.

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-expression-language` | `go.laravel.com` v0.4.0 | v0.4.0 | v0.4.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
37 tests · 252 PHP fixtures · 3 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-expression-language`](https://github.com/bowerbird-si/laravel-rust-expression-language): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Based on [symfony/expression-language](https://github.com/symfony/expression-language). Its licence notice is in [NOTICE](NOTICE).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
