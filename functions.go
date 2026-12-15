// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import "context"

// FunctionFunc evaluates a registered expression function.
// values contains the evaluation variable map (read-only by convention);
// args contains the evaluated positional arguments.
type FunctionFunc func(ctx context.Context, values map[string]any, args []any) (any, error)

// Function represents a named function registered on an [*ExpressionLanguage].
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\ExpressionFunction.
type Function struct {
	// Name is the identifier used in expressions (for example "lower").
	Name string
	// Evaluator is invoked when the function is called during evaluation.
	Evaluator FunctionFunc
}

// NewFunction constructs a [Function] with name and evaluator.
func NewFunction(name string, evaluator FunctionFunc) Function {
	return Function{Name: name, Evaluator: evaluator}
}

// Provider supplies one or more [Function] definitions to an [*ExpressionLanguage].
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\ExpressionFunctionProviderInterface.
type Provider interface {
	Functions() []Function
}

// ProviderFunc adapts a plain function to the [Provider] interface.
type ProviderFunc func() []Function

// Functions implements [Provider].
func (f ProviderFunc) Functions() []Function {
	if f == nil {
		return nil
	}
	return f()
}

// defaultFunctions returns the safe built-in functions registered by default:
// min, max, and count. (Unrestricted constant() and enum() are intentionally
// omitted by default; opt in explicitly with [NewConstantFunctionProvider].)
func defaultFunctions() []Function {
	return []Function{
		NewFunction("min", evalMin),
		NewFunction("max", evalMax),
		NewFunction("count", evalCount),
	}
}

func evalMin(ctx context.Context, _ map[string]any, args []any) (any, error) {
	return evalMinMax(ctx, args, true)
}

func evalMax(ctx context.Context, _ map[string]any, args []any) (any, error) {
	return evalMinMax(ctx, args, false)
}

func evalMinMax(ctx context.Context, args []any, findMin bool) (any, error) {
	fnName := "max"
	if findMin {
		fnName = "min"
	}
	if len(args) == 0 {
		return nil, newRuntimeError(ErrType, "%s() expects at least 1 argument, 0 given", fnName)
	}
	items := args
	if len(args) == 1 {
		if arr, ok := arrayValues(args[0]); ok {
			if len(arr) == 0 {
				return nil, newRuntimeError(ErrRuntime, "%s(): Argument #1 must contain at least one element", fnName)
			}
			items = arr
		} else {
			return nil, newRuntimeError(ErrType, "%s(): Argument #1 must be of type array when called with 1 argument", fnName)
		}
	}

	st := evalStateFromContext(ctx)
	if st == nil {
		st = &evalState{ctx: ctx, limits: DefaultLimits()}
	}
	best := normalizeNumber(items[0])
	for _, item := range items[1:] {
		cur := normalizeNumber(item)
		c, valid, err := phpCompare(st, cur, best)
		if err != nil {
			return nil, err
		}
		if valid {
			if findMin && c < 0 {
				best = cur
			} else if !findMin && c > 0 {
				best = cur
			}
		}
	}
	return best, nil
}

func evalCount(_ context.Context, _ map[string]any, args []any) (any, error) {
	if len(args) != 1 {
		return nil, newRuntimeError(ErrType, "count() expects exactly 1 argument, %d given", len(args))
	}
	switch x := args[0].(type) {
	case []any:
		return int64(len(x)), nil
	case []string:
		return int64(len(x)), nil
	case []int:
		return int64(len(x)), nil
	case []int64:
		return int64(len(x)), nil
	case []float64:
		return int64(len(x)), nil
	case []bool:
		return int64(len(x)), nil
	case map[string]any:
		return int64(len(x)), nil
	case map[int]any:
		return int64(len(x)), nil
	case map[int64]any:
		return int64(len(x)), nil
	case map[any]any:
		return int64(len(x)), nil
	case Countable:
		return int64(x.Count()), nil
	default:
		return nil, newRuntimeError(ErrType, "count(): Argument #1 must be of type Countable|array, %T given", args[0])
	}
}
