# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.3.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-expression-language v0.2.0
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-expression-language@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-expression-language v0.3.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-expression-language v0.1.1
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-expression-language@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-expression-language v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.1] - 2026-12-15

### Changed

- Reworded two diverged parity reasons in `parity.toml` (`function.builtin_constant_enum` and `cache.serialized_parsed_expression`) to use neutral language describing Go behaviour.

## [0.1.0] - 2026-12-15

### Added

- **Core engine (`expressionlanguage`):** Framework-free, stdlib-only, reflection-free Go port of `symfony/expression-language` v8.2.1 covering the lexer, parser, AST, evaluator, `Parse`/`Lint`/`Evaluate`/`EvaluateParsed`, custom functions and `Provider`s, built-in `min`/`max`/`count` (including `COUNT_RECURSIVE`), opt-in `ConstantFunctionProvider` (`constant()`/`enum()` with wildcard allow-lists and scope denial), `*Object`/`*OrderedMap`/`EnumCase` value types, and policy-bound LRU + external `Cache` support.
- **Full operator support:** Arithmetic (with `int64` overflow promotion), bitwise integer/string ops, loose (`==`) and strict (`===`) equality, ordering, `in`/`not in`, `..` ranges, `contains`/`starts with`/`ends with`, `matches` (single-pass PCRE-to-RE2 translation), ternary/short-ternary/else-less ternary, null-safe (`?.`, `?.[]`), and null-coalescing (`??`).
- **Security bounds & fuzzing:** Default `Limits` capping expression length, variable declarations, tokens, AST nesting depth/nodes, evaluation steps, engine memory allocations, range/string lengths, and regex input/compiled RE2 complexity; detached AST cloning and foreign/manual AST validation; redacted core runtime errors; threat model (`design/threat-model.md`); and 3 native Go fuzz targets with committed seed corpora.
- **Laravel for Go adapter (`laravelexpression`):** `laravelexpression.New(...)` package registration against `go.laravel.com` v0.3.0, context helpers (`From`, `Parse`, `Lint`, `Evaluate`, `EvaluateParsed`), `laravelexpression.Rule(...)` form validation rule, and tested HTTP cookbook recipes.
- **PHP parity & documentation:** Verified against 252 PHP 8.5 / Symfony 8.2.1 parity fixtures (`parity.toml`, `level = "full"`, 31 covered + 5 deliberately diverged: no `compile()`/`Compiler`, `CompiledExpressionLanguage`, `SerializedParsedExpression`, `ExpressionFunction::fromPhp()`, or default unrestricted `constant()`/`enum()`), plus full user documentation in `docs/`.
