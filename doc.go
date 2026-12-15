// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

// Package expressionlanguage is a Go port of symfony/expression-language:
// parse, lint, cache, and evaluate expressions with custom functions and
// bounded execution. Community package, not affiliated with Laravel.
//
// The root package imports only the Go standard library (and never uses
// reflection) so it can be used standalone or through the Laravel for Go
// adapter in package laravelexpression.
//
// Upstream: https://github.com/symfony/expression-language
package expressionlanguage
