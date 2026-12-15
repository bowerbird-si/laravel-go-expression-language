// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Version is the version of this module.
const Version = "0.1.0"

// Input budget caps for variable/alias declarations passed to Parse, Lint, or
// Evaluate, enforced before copying, sorting, or building cache keys.
const (
	maxVariableNames     = 4096
	maxVariableNameBytes = 256 * 1024
)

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
	policyHash [32]byte
	parseKey   [32]byte
	validated  bool
	buildErr   error
}

// NewParsedExpression constructs a [*ParsedExpression] from source and a
// validated, detached deep copy of nodes so caller mutations cannot alter the
// stored AST. Any structural or constant-value error is recorded and returned
// when the parsed expression is evaluated.
func NewParsedExpression(expression string, nodes Node) *ParsedExpression {
	cloned, err := cloneNodeChecked(nodes)
	return &ParsedExpression{
		expression: expression,
		nodes:      cloned,
		buildErr:   err,
	}
}

// String returns the original expression string.
func (p *ParsedExpression) String() string {
	if p == nil {
		return ""
	}
	return p.expression
}

// Nodes returns a detached deep copy of the root AST [Node] so callers can
// inspect the tree without mutating cached expressions across requests.
//
// PHP equivalent: ParsedExpression::getNodes().
func (p *ParsedExpression) Nodes() Node {
	if p == nil || p.nodes == nil {
		return nil
	}
	cloned, err := cloneNodeChecked(p.nodes)
	if err != nil {
		return nil
	}
	return cloned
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
// Cached entries are verified against this engine's policy fingerprint and
// exact collision-free parse tuple before reuse.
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
	memCache   *lruCache[[32]byte, *ParsedExpression]
	regexCache *regexCacheManager

	mu         sync.RWMutex
	locked     bool
	functions  map[string]FunctionFunc
	parser     *Parser
	policyHash [32]byte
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

	var memCache *lruCache[[32]byte, *ParsedExpression]
	if !cfg.disableMemoryCache {
		memCache = newLRUCache[[32]byte, *ParsedExpression](normLimits.MaxCacheEntries)
	}

	el := &ExpressionLanguage{
		limits:     normLimits,
		lexer:      lexer,
		extCache:   cfg.cache,
		memCache:   memCache,
		regexCache: newRegexCacheManager(normLimits.MaxRegexCacheEntries),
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
		return fmt.Errorf("%w: invalid function name %q", ErrInvalidConfig, truncateDiagnostic(name, 64))
	}
	if evaluator == nil {
		return fmt.Errorf("%w: function %q has nil evaluator", ErrInvalidConfig, truncateDiagnostic(name, 64))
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

// RegisterProvider atomically validates and registers all functions returned by
// provider. If any function is invalid or the engine is locked, no functions
// from provider are installed.
//
// PHP equivalent: ExpressionLanguage::registerProvider(ExpressionFunctionProviderInterface $provider).
func (e *ExpressionLanguage) RegisterProvider(provider Provider) error {
	if provider == nil {
		return nil
	}
	fns := provider.Functions()
	for _, fn := range fns {
		if fn.Name == "" || !isValidPropertyOperator(fn.Name) {
			return fmt.Errorf("%w: invalid function name %q", ErrInvalidConfig, truncateDiagnostic(fn.Name, 64))
		}
		if fn.Evaluator == nil {
			return fmt.Errorf("%w: function %q has nil evaluator", ErrInvalidConfig, truncateDiagnostic(fn.Name, 64))
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.locked {
		return fmt.Errorf("%w: Registering functions after calling evaluate(), lint() or parse() is not supported", ErrLocked)
	}
	for _, fn := range fns {
		e.functions[fn.Name] = fn.Evaluator
	}
	return nil
}

func (e *ExpressionLanguage) lockAndGetParser() (*Parser, map[string]FunctionFunc, [32]byte) {
	e.mu.RLock()
	if e.locked && e.parser != nil {
		p := e.parser
		fns := e.functions
		ph := e.policyHash
		e.mu.RUnlock()
		return p, fns, ph
	}
	e.mu.RUnlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.locked || e.parser == nil {
		names := make([]string, 0, len(e.functions))
		for k := range e.functions {
			names = append(names, k)
		}
		sort.Strings(names)
		p, _ := NewParserWithLimits(names, e.limits)
		e.parser = p
		e.policyHash = computePolicyHash(e.limits, names)
		e.locked = true
	}
	return e.parser, e.functions, e.policyHash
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

func (e *ExpressionLanguage) validateInputBudgets(expression string, names []string, nameAliases map[string]string) error {
	if len(expression) > e.limits.MaxExpressionLength {
		return newSyntaxErrorWithCause(
			fmt.Sprintf("Expression length %d exceeds the maximum allowed length of %d bytes.", len(expression), e.limits.MaxExpressionLength),
			0, "", "", nil, ErrLimitExceeded,
		)
	}
	totalNames := len(names) + len(nameAliases)
	if totalNames > maxVariableNames {
		return newSyntaxErrorWithCause(
			fmt.Sprintf("Variable declaration count %d exceeds maximum allowed count of %d.", totalNames, maxVariableNames),
			0, "", "", nil, ErrLimitExceeded,
		)
	}
	totalBytes := 0
	for _, n := range names {
		totalBytes += len(n)
		if totalBytes > maxVariableNameBytes {
			return newSyntaxErrorWithCause(
				fmt.Sprintf("Variable declaration bytes exceed maximum allowed limit of %d.", maxVariableNameBytes),
				0, "", "", nil, ErrLimitExceeded,
			)
		}
	}
	for k, v := range nameAliases {
		totalBytes += len(k) + len(v)
		if totalBytes > maxVariableNameBytes {
			return newSyntaxErrorWithCause(
				fmt.Sprintf("Variable declaration bytes exceed maximum allowed limit of %d.", maxVariableNameBytes),
				0, "", "", nil, ErrLimitExceeded,
			)
		}
	}
	return nil
}

func (e *ExpressionLanguage) parseInternal(expression string, names []string, nameAliases map[string]string, flags ParseFlags) (*ParsedExpression, error) {
	parser, _, policyHash := e.lockAndGetParser()

	// Enforce source length and variable declaration budgets BEFORE sorting or
	// allocating cache keys.
	if err := e.validateInputBudgets(expression, names, nameAliases); err != nil {
		return nil, err
	}

	useMem := e.memCache != nil
	useExt := e.extCache != nil

	var parseKey [32]byte
	if useMem || useExt {
		parseKey = computeParseKey(expression, names, nameAliases, flags)
	}

	if useMem {
		if cached, ok := e.memCache.get(parseKey); ok && cached != nil && cached.validated && cached.policyHash == policyHash && cached.parseKey == parseKey {
			return cached, nil
		}
	}

	var extKey string
	if useExt {
		extKey = encodeCacheKey(buildLegacyCacheKey(expression, names, nameAliases, flags))
		if cached, ok := e.extCache.Get(extKey); ok && cached != nil {
			// Accept external cache hit ONLY if it was validated under this exact
			// engine policy (limits + function registry) and collision-free parse tuple.
			if cached.validated && cached.policyHash == policyHash && cached.parseKey == parseKey {
				if useMem {
					e.memCache.set(parseKey, cached)
				}
				return cached, nil
			}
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
		policyHash: policyHash,
		parseKey:   parseKey,
		validated:  true,
	}

	if useExt {
		e.extCache.Set(extKey, parsed)
	}
	if useMem {
		e.memCache.set(parseKey, parsed)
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
	parser, _, _ := e.lockAndGetParser()
	if err := e.validateInputBudgets(expression, names, nil); err != nil {
		return err
	}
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
	_, _, _ = e.lockAndGetParser()
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if len(expression) > e.limits.MaxExpressionLength {
		return nil, newSyntaxErrorWithCause(
			fmt.Sprintf("Expression length %d exceeds the maximum allowed length of %d bytes.", len(expression), e.limits.MaxExpressionLength),
			0, "", "", nil, ErrLimitExceeded,
		)
	}
	if len(values) > maxVariableNames {
		return nil, newSyntaxErrorWithCause(
			fmt.Sprintf("Variable count %d exceeds maximum allowed count of %d.", len(values), maxVariableNames),
			0, "", "", nil, ErrLimitExceeded,
		)
	}
	names := make([]string, 0, len(values))
	totalBytes := 0
	for k := range values {
		totalBytes += len(k)
		if totalBytes > maxVariableNameBytes {
			return nil, newSyntaxErrorWithCause(
				fmt.Sprintf("Variable name bytes exceed maximum allowed limit of %d.", maxVariableNameBytes),
				0, "", "", nil, ErrLimitExceeded,
			)
		}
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
// values, respecting context cancellation and deadlines. Foreign or manually
// constructed ASTs are validated against this engine's limits and registered
// functions before evaluation.
func (e *ExpressionLanguage) EvaluateParsedContext(ctx context.Context, parsed *ParsedExpression, values map[string]any) (any, error) {
	_, fns, policyHash := e.lockAndGetParser()
	if parsed == nil {
		return nil, newRuntimeError(ErrInvalidConfig, "parsed expression is nil")
	}
	if parsed.buildErr != nil {
		return nil, parsed.buildErr
	}
	if parsed.nodes == nil {
		return nil, newRuntimeError(ErrInvalidConfig, "parsed expression is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if !parsed.validated || parsed.policyHash != policyHash {
		if err := validateAST(parsed.nodes, e.limits, fns); err != nil {
			return nil, err
		}
	}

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

// computePolicyHash binds parsed expressions to the exact parser limits and
// sorted registered function set of the engine that validated them.
func computePolicyHash(limits Limits, sortedFunctions []string) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("el-policy-v1\x00"))
	writeUint64 := func(v int) {
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], uint64(v))
		_, _ = h.Write(buf[:])
	}
	writeUint64(limits.MaxExpressionLength)
	writeUint64(limits.MaxTokens)
	writeUint64(limits.MaxNestingDepth)
	writeUint64(limits.MaxNodes)
	writeUint64(len(sortedFunctions))
	for _, name := range sortedFunctions {
		writeUint64(len(name))
		_, _ = h.Write([]byte(name))
	}
	var out [32]byte
	h.Sum(out[:0])
	return out
}

// computeParseKey hashes a collision-free, length-prefixed tuple of
// (version, expression, deduplicated sorted names, sorted aliases, flags).
func computeParseKey(expression string, names []string, nameAliases map[string]string, flags ParseFlags) [32]byte {
	h := sha256.New()
	writeLenStr := func(s string) {
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], uint64(len(s)))
		_, _ = h.Write(buf[:])
		_, _ = h.Write([]byte(s))
	}
	writeUint64 := func(v uint64) {
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], v)
		_, _ = h.Write(buf[:])
	}

	_, _ = h.Write([]byte("el-parse-v1\x00"))
	writeLenStr(expression)
	writeUint64(uint64(flags))

	// Sort and deduplicate plain names.
	sortedNames := make([]string, len(names))
	copy(sortedNames, names)
	sort.Strings(sortedNames)
	uniqueNames := sortedNames[:0]
	for i, n := range sortedNames {
		if i == 0 || n != sortedNames[i-1] {
			uniqueNames = append(uniqueNames, n)
		}
	}
	writeUint64(uint64(len(uniqueNames)))
	for _, n := range uniqueNames {
		writeLenStr(n)
	}

	// Sort aliases by expression name, encoding key and target with distinct lengths.
	aliasKeys := make([]string, 0, len(nameAliases))
	for k := range nameAliases {
		aliasKeys = append(aliasKeys, k)
	}
	sort.Strings(aliasKeys)
	writeUint64(uint64(len(aliasKeys)))
	for _, k := range aliasKeys {
		writeLenStr(k)
		writeLenStr(nameAliases[k])
	}

	var out [32]byte
	h.Sum(out[:0])
	return out
}

// buildLegacyCacheKey builds Symfony's raw external cache key format
// (used for external Cache key lookup, always paired with collision-free
// policyHash + parseKey verification on hit).
func buildLegacyCacheKey(expression string, names []string, nameAliases map[string]string, flags ParseFlags) string {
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
