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

	st := evalStateFromContext(ctx)
	if st == nil {
		st = &evalState{ctx: ctx, limits: DefaultLimits()}
	}

	var best any
	hasBest := false

	consider := func(item any) error {
		cur := normalizeNumber(unwrapTypedNil(item))
		if !hasBest {
			best = cur
			hasBest = true
			return nil
		}
		c, valid, err := phpCompare(st, cur, best)
		if err != nil {
			return err
		}
		if valid {
			if findMin && c < 0 {
				best = cur
			} else if !findMin && c > 0 {
				best = cur
			}
		}
		return nil
	}

	if len(args) == 1 {
		ok, err := iterateArrayEntries(st, args[0], func(_, val any) (bool, error) {
			if err := consider(val); err != nil {
				return true, err
			}
			return false, nil
		})
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, newRuntimeError(ErrType, "%s(): Argument #1 must be of type array when called with 1 argument", fnName)
		}
		if !hasBest {
			return nil, newRuntimeError(ErrRuntime, "%s(): Argument #1 must contain at least one element", fnName)
		}
		return best, nil
	}

	for _, item := range args {
		if err := st.step(); err != nil {
			return nil, err
		}
		if err := consider(item); err != nil {
			return nil, err
		}
	}
	return best, nil
}

// evalCount implements PHP's count($value, $mode = COUNT_NORMAL), supporting
// both mode 0 (COUNT_NORMAL) and mode 1 (COUNT_RECURSIVE) with bounded depth
// and step accounting.
func evalCount(ctx context.Context, _ map[string]any, args []any) (any, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, newRuntimeError(ErrType, "count() expects 1 or 2 arguments, %d given", len(args))
	}

	st := evalStateFromContext(ctx)
	if st == nil {
		st = &evalState{ctx: ctx, limits: DefaultLimits()}
	}

	recursive := false
	if len(args) == 2 {
		mode, err := toInt64(st, args[1])
		if err != nil {
			return nil, err
		}
		switch mode {
		case 0:
			recursive = false
		case 1:
			recursive = true
		default:
			return nil, newRuntimeError(ErrRuntime, "count(): Argument #2 ($mode) must be either COUNT_NORMAL (0) or COUNT_RECURSIVE (1)")
		}
	}

	return countValue(st, args[0], recursive, 0)
}

func countValue(st *evalState, v any, recursive bool, depth int) (int64, error) {
	if depth > maxValueComparisonDepth {
		return 0, newRuntimeError(ErrLimitExceeded, "count() recursion depth exceeds limit %d", maxValueComparisonDepth)
	}
	v = unwrapTypedNil(v)

	if n, ok := arrayLen(v); ok {
		if !recursive {
			return int64(n), nil
		}
		total := int64(0)
		_, err := iterateArrayEntries(st, v, func(_, elem any) (bool, error) {
			total++
			if _, isNested := arrayLen(elem); isNested {
				sub, err := countValue(st, elem, true, depth+1)
				if err != nil {
					return true, err
				}
				total += sub
			}
			return false, nil
		})
		if err != nil {
			return 0, err
		}
		return total, nil
	}

	if c, ok := v.(Countable); ok {
		return int64(c.Count()), nil
	}
	return 0, newRuntimeError(ErrType, "count(): Argument #1 must be of type Countable|array, %T given", v)
}
