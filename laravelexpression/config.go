package laravelexpression

import (
	"fmt"
	"maps"
	"slices"

	el "github.com/bowerbird-si/laravel-go-expression-language"
)

// DefaultValidationMessage is the default error message template used by [Rule].
const DefaultValidationMessage = ":attribute must be a valid expression."

// Config configures the [Package] service registered into a Laravel for Go
// application.
type Config struct {
	// Limits overrides resource bounds for lexing, parsing, caching, and
	// evaluation. Zero fields fall back to [el.DefaultLimits].
	Limits el.Limits

	// Providers registers one or more [el.Provider] instances on startup.
	Providers []el.Provider

	// Functions registers individual [el.Function] callbacks on startup.
	Functions []el.Function

	// Constants and AllowedConstants provide a shortcut to register a
	// [*el.ConstantFunctionProvider] exposing only the allow-listed constants
	// and enum cases. When both are empty, constant() and enum() are not registered.
	Constants        map[string]any
	AllowedConstants []string

	// DisableDefaultFunctions omits the default built-in functions (min, max, count).
	DisableDefaultFunctions bool

	// DisableCache disables the built-in in-memory parsed-expression LRU cache.
	DisableCache bool

	// Cache configures an optional external [el.Cache] checked after the
	// in-memory LRU cache.
	Cache el.Cache

	// Message overrides the default validation failure message template used by
	// [Rule]. Supports :attribute substitution.
	Message string
}

// DefaultConfig returns a [Config] populated with safe defaults.
func DefaultConfig() Config {
	return Config{
		Limits:  el.DefaultLimits(),
		Message: DefaultValidationMessage,
	}
}

// Clone returns a copy of c with cloned slices and maps.
func (c Config) Clone() Config {
	c.Providers = slices.Clone(c.Providers)
	c.Functions = slices.Clone(c.Functions)
	c.AllowedConstants = slices.Clone(c.AllowedConstants)
	if c.Constants != nil {
		c.Constants = maps.Clone(c.Constants)
	}
	return c
}

// Validate checks every field of c by constructing the underlying engine.
func (c Config) Validate() error {
	_, err := c.build()
	return err
}

func (c Config) build() (*el.ExpressionLanguage, error) {
	opts := []el.Option{
		el.WithLimits(c.Limits),
	}
	if c.DisableDefaultFunctions {
		opts = append(opts, el.WithoutDefaultFunctions())
	}
	if c.DisableCache {
		opts = append(opts, el.WithoutCache())
	}
	if c.Cache != nil {
		opts = append(opts, el.WithCache(c.Cache))
	}
	if len(c.Constants) > 0 || len(c.AllowedConstants) > 0 {
		cp, err := el.NewConstantFunctionProvider(c.Constants, c.AllowedConstants)
		if err != nil {
			return nil, fmt.Errorf("constant provider: %w", err)
		}
		opts = append(opts, el.WithProvider(cp))
	}
	for _, p := range c.Providers {
		if p != nil {
			opts = append(opts, el.WithProvider(p))
		}
	}
	for _, fn := range c.Functions {
		opts = append(opts, el.WithFunction(fn))
	}
	engine, err := el.New(opts...)
	if err != nil {
		return nil, err
	}
	return engine, nil
}
