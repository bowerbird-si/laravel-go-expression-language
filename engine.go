// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Version is the version of this module.
const Version = "0.1.0"

// Expression wraps a raw expression source string.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Expression.
type Expression struct {
	expression string
}

// NewExpression constructs an [Expression] from raw source text.
func NewExpression(expression string) Expression {
	return Expression{expression: expression}
}

// String returns the raw expression source string.
func (e Expression) String() string {
	return e.expression
}

// ParsedExpression holds an immutable, already-parsed AST alongside its
// original source string. A *ParsedExpression is safe for concurrent evaluation
// across goroutines.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\ParsedExpression.
type ParsedExpression struct {
	expression string
	nodes      Node
	variables  []string
}

// NewParsedExpression constructs a [*ParsedExpression] from source and root AST node.
func NewParsedExpression(expression string, nodes Node) *ParsedExpression {
	return &ParsedExpression{
		expression: expression,
		nodes:      nodes,
	}
}

// String returns the original expression string.
func (p *ParsedExpression) String() string {
	if p == nil {
		return ""
	}
	return p.expression
}

// Nodes returns the root AST [Node].
//
// PHP equivalent: ParsedExpression::getNodes().
func (p *ParsedExpression) Nodes() Node {
	if p == nil {
		return nil
	}
	return p.nodes
}

// Dump renders the parsed AST back into canonical expression syntax.
//
// PHP equivalent: $parsed->getNodes()->dump().
func (p *ParsedExpression) Dump() string {
	if p == nil || p.nodes == nil {
		return ""
	}
	return p.nodes.Dump()
}

// Variables returns a sorted copy of the variable names referenced by the expression.
func (p *ParsedExpression) Variables() []string {
	if p == nil || len(p.variables) == 0 {
		return nil
	}
	out := make([]string, len(p.variables))
	copy(out, p.variables)
	return out
}

// Option configures an [*ExpressionLanguage] created by [New].
type Option func(*engineConfig) error

type engineConfig struct {
	limits              Limits
	limitsSet           bool
	cache               Cache
	disableMemoryCache  bool
	disableDefaultFuncs bool
	providers           []Provider
	functions           []Function
}

// WithLimits sets custom resource bounds for lexing, parsing, caching, and
// evaluation. Zero fields use [DefaultLimits]; negative or out-of-range values
// cause [New] to return [ErrInvalidConfig].
func WithLimits(limits Limits) Option {
	return func(c *engineConfig) error {
		c.limits = limits
		c.limitsSet = true
		return nil
	}
}

// WithCache configures an external parsed-expression [Cache] checked after the
// bounded in-memory LRU cache (matching Symfony's CacheItemPoolInterface).
func WithCache(cache Cache) Option {
	return func(c *engineConfig) error {
		c.cache = cache
		return nil
	}
}

// WithoutCache disables the built-in in-memory parsed-expression LRU cache.
func WithoutCache() Option {
	return func(c *engineConfig) error {
		c.disableMemoryCache = true
		return nil
	}
}

// WithProvider registers a [Provider] during [New].
func WithProvider(provider Provider) Option {
	return func(c *engineConfig) error {
		if provider != nil {
			c.providers = append(c.providers, provider)
		}
		return nil
	}
}

// WithFunction registers a [Function] during [New].
func WithFunction(fn Function) Option {
	return func(c *engineConfig) error {
		c.functions = append(c.functions, fn)
		return nil
	}
}

// WithoutDefaultFunctions omits the default built-in functions (`min`, `max`,
// `count`), starting with an empty function registry.
func WithoutDefaultFunctions() Option {
	return func(c *engineConfig) error {
		c.disableDefaultFuncs = true
		return nil
	}
}

// ExpressionLanguage parses, lints, caches, and evaluates expressions.
//
// Once [ExpressionLanguage.Parse], [ExpressionLanguage.Lint], or
// [ExpressionLanguage.Evaluate] has been called, the function registry is
// locked and further calls to [ExpressionLanguage.Register],
// [ExpressionLanguage.AddFunction], or [ExpressionLanguage.RegisterProvider]
// return [ErrLocked], matching Symfony's ExpressionLanguage.
//
// After registration finishes, an [*ExpressionLanguage] is safe for concurrent
// use across goroutines.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\ExpressionLanguage.
type ExpressionLanguage struct {
	limits     Limits
	lexer      *Lexer
	extCache   Cache
	memCache   *lruCache[string, *ParsedExpression]
	regexCache *lruCache[string, *compiledRegex]

	mu        sync.RWMutex
	locked    bool
	functions map[string]FunctionFunc
	parser    *Parser
}

// New constructs an [*ExpressionLanguage] with [DefaultLimits], the default
// built-in functions (`min`, `max`, `count`), and an in-memory LRU cache of up
// to [DefaultMaxCacheEntries] parsed expressions.
func New(opts ...Option) (*ExpressionLanguage, error) {
	cfg := engineConfig{
		limits: DefaultLimits(),
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	normLimits, err := cfg.limits.normalize()
	if err != nil {
		return nil, err
	}
	lexer, err := NewLexerWithLimits(normLimits)
	if err != nil {
		return nil, err
	}

	var memCache *lruCache[string, *ParsedExpression]
	if !cfg.disableMemoryCache {
		memCache = newLRUCache[string, *ParsedExpression](normLimits.MaxCacheEntries)
	}

	el := &ExpressionLanguage{
		limits:     normLimits,
		lexer:      lexer,
		extCache:   cfg.cache,
		memCache:   memCache,
		regexCache: newLRUCache[string, *compiledRegex](normLimits.MaxRegexCacheEntries),
		functions:  make(map[string]FunctionFunc),
	}

	if !cfg.disableDefaultFuncs {
		for _, fn := range defaultFunctions() {
			if err := el.AddFunction(fn); err != nil {
				return nil, err
			}
		}
	}
	for _, provider := range cfg.providers {
		if err := el.RegisterProvider(provider); err != nil {
			return nil, err
		}
	}
	for _, fn := range cfg.functions {
		if err := el.AddFunction(fn); err != nil {
			return nil, err
		}
	}

	return el, nil
}

// Limits returns a copy of the engine's effective resource [Limits].
func (e *ExpressionLanguage) Limits() Limits {
	return e.limits
}

// Register registers a function evaluator under name. Returns [ErrLocked] if
// called after Parse, Lint, or Evaluate.
//
// PHP equivalent: ExpressionLanguage::register($name, $compiler, $evaluator).
func (e *ExpressionLanguage) Register(name string, evaluator FunctionFunc) error {
	if name == "" || !isValidPropertyOperator(name) {
		return fmt.Errorf("%w: invalid function name %q", ErrInvalidConfig, name)
	}
	if evaluator == nil {
		return fmt.Errorf("%w: function %q has nil evaluator", ErrInvalidConfig, name)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.locked {
		return fmt.Errorf("%w: Registering functions after calling evaluate(), lint() or parse() is not supported", ErrLocked)
	}
	e.functions[name] = evaluator
	return nil
}

// AddFunction registers fn on the engine. Returns [ErrLocked] if called after
// Parse, Lint, or Evaluate.
//
// PHP equivalent: ExpressionLanguage::addFunction(ExpressionFunction $function).
func (e *ExpressionLanguage) AddFunction(fn Function) error {
	return e.Register(fn.Name, fn.Evaluator)
}

// RegisterProvider registers all functions returned by provider. Returns
// [ErrLocked] if called after Parse, Lint, or Evaluate.
//
// PHP equivalent: ExpressionLanguage::registerProvider(ExpressionFunctionProviderInterface $provider).
func (e *ExpressionLanguage) RegisterProvider(provider Provider) error {
	if provider == nil {
		return nil
	}
	for _, fn := range provider.Functions() {
		if err := e.AddFunction(fn); err != nil {
			return err
		}
	}
	return nil
}

func (e *ExpressionLanguage) lockAndGetParser() (*Parser, map[string]FunctionFunc) {
	e.mu.RLock()
	if e.locked && e.parser != nil {
		p := e.parser
		fns := e.functions
		e.mu.RUnlock()
		return p, fns
	}
	e.mu.RUnlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.locked || e.parser == nil {
		names := make([]string, 0, len(e.functions))
		for k := range e.functions {
			names = append(names, k)
		}
		p, _ := NewParserWithLimits(names, e.limits)
		e.parser = p
		e.locked = true
	}
	return e.parser, e.functions
}

// Parse lexes and parses expression against allowed variable names, caching the
// resulting [*ParsedExpression].
//
// PHP equivalent: ExpressionLanguage::parse($expression, array $names, int $flags = 0).
func (e *ExpressionLanguage) Parse(expression string, names []string) (*ParsedExpression, error) {
	return e.ParseWithFlags(expression, names, 0)
}

// ParseWithFlags lexes and parses expression with the given [ParseFlags],
// caching the resulting [*ParsedExpression].
//
// PHP equivalent: ExpressionLanguage::parse($expression, array $names, int $flags).
func (e *ExpressionLanguage) ParseWithFlags(expression string, names []string, flags ParseFlags) (*ParsedExpression, error) {
	return e.parseInternal(expression, names, nil, flags)
}

// ParseWithAliases parses expression using nameAliases (mapping expression
// variable name -> evaluation key name) and optional extra names.
func (e *ExpressionLanguage) ParseWithAliases(expression string, names []string, nameAliases map[string]string, flags ParseFlags) (*ParsedExpression, error) {
	return e.parseInternal(expression, names, nameAliases, flags)
}

func (e *ExpressionLanguage) parseInternal(expression string, names []string, nameAliases map[string]string, flags ParseFlags) (*ParsedExpression, error) {
	parser, _ := e.lockAndGetParser()
	cacheKey := buildCacheKey(expression, names, nameAliases, flags)

	if e.memCache != nil {
		if cached, ok := e.memCache.get(cacheKey); ok {
			return cached, nil
		}
	}

	if e.extCache != nil {
		encodedKey := encodeCacheKey(cacheKey)
		if cached, ok := e.extCache.Get(encodedKey); ok && cached != nil {
			if e.memCache != nil {
				e.memCache.set(cacheKey, cached)
			}
			return cached, nil
		}
	}

	stream, err := e.lexer.Tokenize(expression)
	if err != nil {
		return nil, err
	}
	node, vars, err := parser.parseWithVariables(stream, names, nameAliases, flags)
	if err != nil {
		return nil, err
	}

	parsed := &ParsedExpression{
		expression: expression,
		nodes:      node,
		variables:  vars,
	}

	if e.extCache != nil {
		e.extCache.Set(encodeCacheKey(cacheKey), parsed)
	}
	if e.memCache != nil {
		e.memCache.set(cacheKey, parsed)
	}

	return parsed, nil
}

// Lint validates the syntax and variable/function references of expression
// without caching or evaluating it.
//
// PHP equivalent: ExpressionLanguage::lint($expression, array $names, int $flags = 0).
func (e *ExpressionLanguage) Lint(expression string, names []string) error {
	return e.LintWithFlags(expression, names, 0)
}

// LintWithFlags validates expression with the given [ParseFlags].
//
// PHP equivalent: ExpressionLanguage::lint($expression, array $names, int $flags).
func (e *ExpressionLanguage) LintWithFlags(expression string, names []string, flags ParseFlags) error {
	parser, _ := e.lockAndGetParser()
	stream, err := e.lexer.Tokenize(expression)
	if err != nil {
		return err
	}
	return parser.Lint(stream, names, flags)
}

// Evaluate parses (with caching) and evaluates expression against values.
//
// PHP equivalent: ExpressionLanguage::evaluate($expression, array $values = []).
func (e *ExpressionLanguage) Evaluate(expression string, values map[string]any) (any, error) {
	return e.EvaluateContext(context.Background(), expression, values)
}

// EvaluateContext parses (with caching) and evaluates expression against values,
// respecting context cancellation and deadlines.
func (e *ExpressionLanguage) EvaluateContext(ctx context.Context, expression string, values map[string]any) (any, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	names := make([]string, 0, len(values))
	for k := range values {
		names = append(names, k)
	}
	parsed, err := e.Parse(expression, names)
	if err != nil {
		return nil, err
	}
	return e.EvaluateParsedContext(ctx, parsed, values)
}

// EvaluateParsed evaluates an already-parsed [*ParsedExpression] against values.
//
// PHP equivalent: ExpressionLanguage::evaluate(ParsedExpression $expression, array $values = []).
func (e *ExpressionLanguage) EvaluateParsed(parsed *ParsedExpression, values map[string]any) (any, error) {
	return e.EvaluateParsedContext(context.Background(), parsed, values)
}

// EvaluateParsedContext evaluates an already-parsed [*ParsedExpression] against
// values, respecting context cancellation and deadlines.
func (e *ExpressionLanguage) EvaluateParsedContext(ctx context.Context, parsed *ParsedExpression, values map[string]any) (any, error) {
	if parsed == nil || parsed.nodes == nil {
		return nil, newRuntimeError(ErrInvalidConfig, "parsed expression is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_, fns := e.lockAndGetParser()

	st := &evalState{
		ctx:        ctx,
		limits:     e.limits,
		functions:  fns,
		values:     values,
		regexCache: e.regexCache,
	}
	st.ctx = withEvalState(ctx, st)

	return st.eval(parsed.nodes)
}

// buildCacheKey builds a deterministic cache key matching Symfony's
// ExpressionLanguage::parse() key construction (sorted names, optional alias,
// optional non-zero flags).
func buildCacheKey(expression string, names []string, nameAliases map[string]string, flags ParseFlags) string {
	type entry struct {
		exprName string
		item     string
	}
	entries := make([]entry, 0, len(names)+len(nameAliases))
	for _, n := range names {
		entries = append(entries, entry{exprName: n, item: n})
	}
	for exprName, target := range nameAliases {
		entries = append(entries, entry{exprName: exprName, item: target + ":" + exprName})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].exprName != entries[j].exprName {
			return entries[i].exprName < entries[j].exprName
		}
		return entries[i].item < entries[j].item
	})

	items := make([]string, len(entries))
	for i, ent := range entries {
		items[i] = ent.item
	}

	var b strings.Builder
	b.WriteString(expression)
	b.WriteString("//")
	b.WriteString(strings.Join(items, "|"))
	if flags != 0 {
		b.WriteString("//")
		b.WriteString(strconv.FormatUint(uint64(flags), 10))
	}
	return b.String()
}

// encodeCacheKey percent-encodes key matching PHP's rawurlencode() (spaces as %20).
func encodeCacheKey(key string) string {
	return strings.ReplaceAll(url.QueryEscape(key), "+", "%20")
}
