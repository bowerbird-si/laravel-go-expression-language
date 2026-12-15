package expressionlanguage

import (
	"context"
	"fmt"
	"math"
)

// PropertyResolver exposes named properties to expression property access
// (for example `user.name`). Only properties explicitly returned by
// ResolveProperty are accessible; the engine never uses reflection to inspect
// arbitrary Go struct fields.
type PropertyResolver interface {
	// ResolveProperty looks up property name. Return (value, true, nil) when
	// the property exists, (nil, false, nil) when it does not exist, or an
	// error if reading failed.
	ResolveProperty(name string) (value any, ok bool, err error)
}

// MethodInvoker exposes named methods to expression method calls
// (for example `user.hasRole("admin")`). Only methods explicitly handled by
// InvokeMethod are callable; the engine never uses reflection to invoke
// arbitrary Go methods.
type MethodInvoker interface {
	// InvokeMethod invokes method name with evaluated args. Return
	// (result, true, nil) when handled, (nil, false, nil) when the method
	// does not exist on the receiver, or an error when execution fails.
	InvokeMethod(ctx context.Context, name string, args []any) (result any, ok bool, err error)
}

// ArrayAccess exposes custom keyed lookup for subscript expressions (`x[k]`),
// matching PHP's \ArrayAccess interface.
type ArrayAccess interface {
	// OffsetExists reports whether key exists in the container.
	OffsetExists(key any) bool
	// OffsetGet retrieves the value for key.
	OffsetGet(key any) (any, error)
}

// Countable exposes an item count for the built-in `count()` function,
// matching PHP's \Countable interface.
type Countable interface {
	Count() int
}

// MethodFunc is a callback exposed as a method on an [*Object].
type MethodFunc func(ctx context.Context, args []any) (any, error)

// Object is a concrete, reflection-free value implementing [PropertyResolver]
// and [MethodInvoker] from caller-supplied property and method maps.
type Object struct {
	// TypeName is an optional display name included in missing-method errors.
	TypeName string
	// Properties holds explicitly exposed property values.
	Properties map[string]any
	// Methods holds explicitly exposed callable methods.
	Methods map[string]MethodFunc
}

// NewObject creates an [*Object] with initialized property and method maps.
func NewObject(typeName string) *Object {
	return &Object{
		TypeName:   typeName,
		Properties: make(map[string]any),
		Methods:    make(map[string]MethodFunc),
	}
}

// WithProperty sets a property on o and returns o for chaining.
func (o *Object) WithProperty(name string, value any) *Object {
	if o.Properties == nil {
		o.Properties = make(map[string]any)
	}
	o.Properties[name] = value
	return o
}

// WithMethod sets a callable method on o and returns o for chaining.
func (o *Object) WithMethod(name string, fn MethodFunc) *Object {
	if o.Methods == nil {
		o.Methods = make(map[string]MethodFunc)
	}
	o.Methods[name] = fn
	return o
}

// ResolveProperty implements [PropertyResolver].
func (o *Object) ResolveProperty(name string) (any, bool, error) {
	if o == nil || o.Properties == nil {
		return nil, false, nil
	}
	v, ok := o.Properties[name]
	return v, ok, nil
}

// InvokeMethod implements [MethodInvoker].
func (o *Object) InvokeMethod(ctx context.Context, name string, args []any) (any, bool, error) {
	if o == nil || o.Methods == nil {
		return nil, false, nil
	}
	fn, ok := o.Methods[name]
	if !ok || fn == nil {
		return nil, false, nil
	}
	res, err := fn(ctx, args)
	return res, true, err
}

// EnumCase represents a PHP unit or backed enum case exposed via
// [ConstantFunctionProvider] and `enum()`. It implements [PropertyResolver]
// exposing `.name` (and `.value` for backed enums).
type EnumCase struct {
	// Enum is the qualified enum type name (for example "App\\Status").
	Enum string
	// Name is the case name (exposed via `.name`).
	Name string
	// Value is the backing value for backed enums (exposed via `.value`).
	Value any
	// Backed reports whether this case has a backing value.
	Backed bool
}

// NewUnitEnumCase constructs a unit enum case with `.name`.
func NewUnitEnumCase(enumType, caseName string) EnumCase {
	return EnumCase{Enum: enumType, Name: caseName}
}

// NewBackedEnumCase constructs a backed enum case with `.name` and `.value`.
func NewBackedEnumCase(enumType, caseName string, value any) EnumCase {
	return EnumCase{Enum: enumType, Name: caseName, Value: normalizeNumber(value), Backed: true}
}

// ResolveProperty implements [PropertyResolver], exposing only `.name` and
// (when Backed is true) `.value`.
func (e EnumCase) ResolveProperty(name string) (any, bool, error) {
	switch name {
	case "name":
		return e.Name, true, nil
	case "value":
		if e.Backed {
			return e.Value, true, nil
		}
		return nil, false, nil
	default:
		return nil, false, nil
	}
}

// isObjectValue reports whether v is treated as an object (distinct from arrays
// and scalars) by GetAttrNode.
func isObjectValue(v any) bool {
	if v == nil {
		return false
	}
	switch v.(type) {
	case PropertyResolver, MethodInvoker:
		return true
	default:
		return false
	}
}

// isArrayLikeValue reports whether v supports PHP array indexing ([]any,
// typed slices, maps, or ArrayAccess). Strings are handled separately where
// PHP permits string offset access.
func isArrayLikeValue(v any) bool {
	if v == nil {
		return false
	}
	switch v.(type) {
	case []any, []string, []int, []int64, []float64, []bool,
		map[string]any, map[int]any, map[int64]any, map[any]any,
		ArrayAccess:
		return true
	default:
		return false
	}
}

func objectTypeName(v any) string {
	if obj, ok := v.(*Object); ok && obj != nil && obj.TypeName != "" {
		return obj.TypeName
	}
	if ec, ok := v.(EnumCase); ok && ec.Enum != "" {
		return ec.Enum
	}
	return fmt.Sprintf("%T", v)
}

// normalizeNumber converts Go numeric types into canonical int64 or float64
// matching PHP's int/float model. Non-numeric values are returned unchanged.
func normalizeNumber(v any) any {
	switch x := v.(type) {
	case int:
		return int64(x)
	case int8:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case int64:
		return x
	case uint:
		if uint64(x) <= math.MaxInt64 {
			return int64(x)
		}
		return float64(x)
	case uint8:
		return int64(x)
	case uint16:
		return int64(x)
	case uint32:
		return int64(x)
	case uint64:
		if x <= math.MaxInt64 {
			return int64(x)
		}
		return float64(x)
	case float32:
		return float64(x)
	case float64:
		return x
	default:
		return v
	}
}
