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

// MapEntry is a single ordered key/value pair inside an [*OrderedMap].
type MapEntry struct {
	Key   any
	Value any
}

// OrderedMap preserves insertion order for associative arrays evaluated from
// hash literals (such as `{a: 1, b: 2}`), matching PHP array key-order
// semantics for strict equality (`===`), relational comparison, and `min`/`max`.
type OrderedMap struct {
	entries []MapEntry
	index   map[any]int
}

// NewOrderedMap constructs an empty [*OrderedMap] with optional initial capacity.
func NewOrderedMap(capacity int) *OrderedMap {
	if capacity < 0 {
		capacity = 0
	}
	return &OrderedMap{
		entries: make([]MapEntry, 0, capacity),
		index:   make(map[any]int, capacity),
	}
}

// Set inserts or updates key while preserving original insertion order for
// existing keys (matching PHP associative arrays).
func (m *OrderedMap) Set(key, value any) {
	if m.index == nil {
		m.index = make(map[any]int)
	}
	if idx, exists := m.index[key]; exists {
		m.entries[idx].Value = value
		return
	}
	m.index[key] = len(m.entries)
	m.entries = append(m.entries, MapEntry{Key: key, Value: value})
}

// Len returns the number of entries in m.
func (m *OrderedMap) Len() int {
	if m == nil {
		return 0
	}
	return len(m.entries)
}

// Count implements [Countable].
func (m *OrderedMap) Count() int {
	return m.Len()
}

// Get retrieves the value stored under key.
func (m *OrderedMap) Get(key any) (any, bool) {
	if m == nil || m.index == nil {
		return nil, false
	}
	nk, err := normalizePHPArrayKey(key)
	if err != nil {
		return nil, false
	}
	idx, ok := m.index[nk]
	if !ok {
		return nil, false
	}
	return m.entries[idx].Value, true
}

// OffsetExists implements [ArrayAccess].
func (m *OrderedMap) OffsetExists(key any) bool {
	_, ok := m.Get(key)
	return ok
}

// OffsetGet implements [ArrayAccess].
func (m *OrderedMap) OffsetGet(key any) (any, error) {
	v, ok := m.Get(key)
	if !ok {
		return nil, newRuntimeError(ErrRuntime, "Undefined array key.")
	}
	return v, nil
}

// Entries returns a shallow copy of the ordered key/value entries.
func (m *OrderedMap) Entries() []MapEntry {
	if m == nil || len(m.entries) == 0 {
		return nil
	}
	out := make([]MapEntry, len(m.entries))
	copy(out, m.entries)
	return out
}

// ToStringMap converts m to map[string]any when all keys are strings.
func (m *OrderedMap) ToStringMap() (map[string]any, bool) {
	if m == nil {
		return nil, false
	}
	out := make(map[string]any, len(m.entries))
	for _, ent := range m.entries {
		sk, ok := ent.Key.(string)
		if !ok {
			return nil, false
		}
		out[sk] = ent.Value
	}
	return out, true
}

// EnumCase represents a PHP unit or backed enum case exposed via
// [ConstantFunctionProvider] and `enum()`. It implements [PropertyResolver]
// exposing `.name` (and `.value` for backed enums).
type EnumCase struct {
	// Enum is the qualified enum type name (for example "App\\Status").
	Enum string
	// Name is the case name (exposed via `.name`).
	Name string
	// Value is the backing value for backed enums (string or int64, exposed via `.value`).
	Value any
	// Backed reports whether this case has a backing value.
	Backed bool
}

// NewUnitEnumCase constructs a unit enum case with `.name`.
func NewUnitEnumCase(enumType, caseName string) EnumCase {
	return EnumCase{Enum: enumType, Name: caseName}
}

// NewBackedEnumCase constructs a backed enum case with `.name` and `.value`.
// PHP backed enums accept string or int backing values.
func NewBackedEnumCase(enumType, caseName string, value any) EnumCase {
	norm := normalizeNumber(value)
	switch norm.(type) {
	case string, int64:
	default:
		norm = fmt.Sprint(value)
	}
	return EnumCase{Enum: enumType, Name: caseName, Value: norm, Backed: true}
}

// enumCasesEqual compares two EnumCase values without using Go struct equality
// on the interface-typed Value field, preventing panics if a caller constructed
// an EnumCase with a non-comparable Value (such as a slice or map).
func enumCasesEqual(a, b EnumCase) bool {
	if a.Enum != b.Enum || a.Name != b.Name || a.Backed != b.Backed {
		return false
	}
	if !a.Backed {
		return true
	}
	av := normalizeNumber(a.Value)
	bv := normalizeNumber(b.Value)
	switch ax := av.(type) {
	case nil:
		return bv == nil
	case string:
		bx, ok := bv.(string)
		return ok && ax == bx
	case int64:
		bx, ok := bv.(int64)
		return ok && ax == bx
	case float64:
		bx, ok := bv.(float64)
		return ok && ax == bx
	case bool:
		bx, ok := bv.(bool)
		return ok && ax == bx
	default:
		return false
	}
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
// and scalars) by GetAttrNode. Typed-nil *Object and *EnumCase pointers are
// treated as nil (non-objects) to prevent method dispatch panics.
func isObjectValue(v any) bool {
	v = unwrapTypedNil(v)
	if v == nil {
		return false
	}
	if _, ok := v.(*OrderedMap); ok {
		return false
	}
	switch v.(type) {
	case PropertyResolver, MethodInvoker:
		return true
	default:
		return false
	}
}

// unwrapTypedNil converts known typed-nil pointers to untyped nil so downstream
// nil checks and method calls never panic.
func unwrapTypedNil(v any) any {
	switch x := v.(type) {
	case *Object:
		if x == nil {
			return nil
		}
	case *EnumCase:
		if x == nil {
			return nil
		}
		return *x
	case *OrderedMap:
		if x == nil {
			return nil
		}
	}
	return v
}

// isArrayLikeValue reports whether v supports PHP array indexing ([]any,
// typed slices, maps, *OrderedMap, or ArrayAccess). Strings are handled
// separately where PHP permits string offset access under null-coalescing.
func isArrayLikeValue(v any) bool {
	v = unwrapTypedNil(v)
	if v == nil {
		return false
	}
	switch v.(type) {
	case []any, []string, []int, []int64, []float64, []bool,
		map[string]any, map[int]any, map[int64]any, map[any]any,
		*OrderedMap, ArrayAccess:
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
