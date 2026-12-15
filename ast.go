// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Node is a parsed AST node. All concrete node types are immutable after parsing
// and safe to evaluate concurrently from multiple goroutines.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\Node.
type Node interface {
	// Dump returns a canonical expression string that parses back to an
	// equivalent AST.
	Dump() string
	// String returns a human-readable tree representation of the node.
	String() string
	children() []Node
	nodeMarker()
}

// ConstantNode represents a literal value (bool, int64, float64, string, nil,
// or an identifier in a property/method access).
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\ConstantNode.
type ConstantNode struct {
	Value        any
	IsIdentifier bool
	IsNullSafe   bool
}

func (*ConstantNode) nodeMarker()      {}
func (*ConstantNode) children() []Node { return nil }

// Dump formats the constant back into expression syntax.
func (n *ConstantNode) Dump() string {
	if n.IsIdentifier {
		return formatTokenValue(n.Value)
	}
	return dumpConstantValue(n.Value)
}

// String returns the node tree representation.
func (n *ConstantNode) String() string {
	return fmt.Sprintf("ConstantNode(value: %s)", formatNodeAttr(n.Value))
}

// NameNode represents a variable reference.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\NameNode.
type NameNode struct {
	Name string
}

func (*NameNode) nodeMarker()      {}
func (*NameNode) children() []Node { return nil }

// Dump returns the variable name.
func (n *NameNode) Dump() string { return n.Name }

// String returns the node tree representation.
func (n *NameNode) String() string {
	return fmt.Sprintf("NameNode(name: '%s')", n.Name)
}

// NullCoalescedNameNode represents an unknown variable immediately followed by "??".
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\NullCoalescedNameNode.
type NullCoalescedNameNode struct {
	Name string
}

func (*NullCoalescedNameNode) nodeMarker()      {}
func (*NullCoalescedNameNode) children() []Node { return nil }

// Dump returns "<name> ?? null".
func (n *NullCoalescedNameNode) Dump() string { return n.Name + " ?? null" }

// String returns the node tree representation.
func (n *NullCoalescedNameNode) String() string {
	return fmt.Sprintf("NullCoalescedNameNode(name: '%s')", n.Name)
}

// UnaryNode represents a unary operation ("not", "!", "+", "-", "~").
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\UnaryNode.
type UnaryNode struct {
	Operator string
	Node     Node
}

func (*UnaryNode) nodeMarker() {}
func (n *UnaryNode) children() []Node {
	if n.Node == nil {
		return nil
	}
	return []Node{n.Node}
}

// Dump returns "(<op> <node>)".
func (n *UnaryNode) Dump() string {
	return "(" + n.Operator + " " + n.Node.Dump() + ")"
}

// String returns the node tree representation.
func (n *UnaryNode) String() string {
	return formatNodeTree("UnaryNode", fmt.Sprintf("operator: '%s'", n.Operator), n.children())
}

// BinaryNode represents a binary operation.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\BinaryNode.
type BinaryNode struct {
	Operator string
	Left     Node
	Right    Node
}

func (*BinaryNode) nodeMarker() {}
func (n *BinaryNode) children() []Node {
	return []Node{n.Left, n.Right}
}

// Dump returns "(<left> <op> <right>)".
func (n *BinaryNode) Dump() string {
	return "(" + n.Left.Dump() + " " + n.Operator + " " + n.Right.Dump() + ")"
}

// String returns the node tree representation.
func (n *BinaryNode) String() string {
	return formatNodeTree("BinaryNode", fmt.Sprintf("operator: '%s'", n.Operator), n.children())
}

// ConditionalNode represents ternary ("a ? b : c") and short ternary ("a ?: c") expressions.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\ConditionalNode.
type ConditionalNode struct {
	Condition Node
	TrueExpr  Node
	FalseExpr Node
	// IsShortTernary records whether this node came from "a ?: c" so Condition
	// is evaluated only once.
	IsShortTernary bool
}

func (*ConditionalNode) nodeMarker() {}
func (n *ConditionalNode) children() []Node {
	if n.IsShortTernary {
		return []Node{n.Condition, n.FalseExpr}
	}
	return []Node{n.Condition, n.TrueExpr, n.FalseExpr}
}

// Dump formats the ternary or short ternary expression.
func (n *ConditionalNode) Dump() string {
	if n.IsShortTernary {
		return "(" + n.Condition.Dump() + " ?: " + n.FalseExpr.Dump() + ")"
	}
	return "(" + n.Condition.Dump() + " ? " + n.TrueExpr.Dump() + " : " + n.FalseExpr.Dump() + ")"
}

// String returns the node tree representation.
func (n *ConditionalNode) String() string {
	return formatNodeTree("ConditionalNode", "", n.children())
}

// NullCoalesceNode represents a null-coalescing expression ("a ?? b").
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\NullCoalesceNode.
type NullCoalesceNode struct {
	Left  Node
	Right Node
}

func (*NullCoalesceNode) nodeMarker() {}
func (n *NullCoalesceNode) children() []Node {
	return []Node{n.Left, n.Right}
}

// Dump returns "((<left>) ?? (<right>))".
func (n *NullCoalesceNode) Dump() string {
	return "((" + n.Left.Dump() + ") ?? (" + n.Right.Dump() + "))"
}

// String returns the node tree representation.
func (n *NullCoalesceNode) String() string {
	return formatNodeTree("NullCoalesceNode", "", n.children())
}

// ArrayElement is a key/value pair inside an [*ArrayNode].
type ArrayElement struct {
	Key   Node
	Value Node
}

// ArrayNode represents an array literal ("[1, 2]") or hash literal ("{a: 1}").
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\ArrayNode.
type ArrayNode struct {
	Elements []ArrayElement
	index    int64
}

func (*ArrayNode) nodeMarker() {}

// AddElement appends value with an optional explicit key (auto-incrementing from 0 when key is nil).
func (n *ArrayNode) AddElement(value Node, key Node) {
	if key == nil {
		key = &ConstantNode{Value: n.index}
		n.index++
	}
	n.Elements = append(n.Elements, ArrayElement{Key: key, Value: value})
}

func (n *ArrayNode) children() []Node {
	if len(n.Elements) == 0 {
		return nil
	}
	out := make([]Node, 0, len(n.Elements)*2)
	for _, el := range n.Elements {
		out = append(out, el.Key, el.Value)
	}
	return out
}

func (n *ArrayNode) isHash() bool {
	for i, el := range n.Elements {
		cn, ok := el.Key.(*ConstantNode)
		if !ok || cn == nil {
			return true
		}
		iv, ok := cn.Value.(int64)
		if !ok || iv != int64(i) {
			return true
		}
	}
	return false
}

// Dump formats the array or hash literal.
func (n *ArrayNode) Dump() string {
	isList := !n.isHash()

	var b strings.Builder
	if isList {
		b.WriteByte('[')
	} else {
		b.WriteByte('{')
	}
	for i, el := range n.Elements {
		if i > 0 {
			b.WriteString(", ")
		}
		if !isList {
			key := el.Key
			if cn, ok := key.(*ConstantNode); ok && isSimpleHashKey(cn.Value) {
				b.WriteString(cn.Dump())
			} else {
				b.WriteByte('(')
				b.WriteString(key.Dump())
				b.WriteByte(')')
			}
			b.WriteString(": ")
		}
		b.WriteString(el.Value.Dump())
	}
	if isList {
		b.WriteByte(']')
	} else {
		b.WriteByte('}')
	}
	return b.String()
}

// String returns the node tree representation.
func (n *ArrayNode) String() string {
	return formatNodeTree("ArrayNode", "", n.children())
}

func isSimpleHashKey(v any) bool {
	switch k := v.(type) {
	case string:
		return true
	case int64:
		return k >= 0
	case float64:
		return k >= 0
	default:
		return false
	}
}

// ArgumentsNode represents a comma-separated argument list for function or method calls.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\ArgumentsNode.
type ArgumentsNode struct {
	Args []Node
}

func (*ArgumentsNode) nodeMarker() {}
func (n *ArgumentsNode) children() []Node {
	return n.Args
}

// Dump formats the comma-separated arguments.
func (n *ArgumentsNode) Dump() string {
	parts := make([]string, len(n.Args))
	for i, arg := range n.Args {
		parts[i] = arg.Dump()
	}
	return strings.Join(parts, ", ")
}

// String returns the node tree representation.
func (n *ArgumentsNode) String() string {
	return formatNodeTree("ArgumentsNode", "", n.Args)
}

// FunctionNode represents a function invocation ("min(1, 2)").
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\FunctionNode.
type FunctionNode struct {
	Name      string
	Arguments *ArgumentsNode
}

func (*FunctionNode) nodeMarker() {}
func (n *FunctionNode) children() []Node {
	if n.Arguments == nil {
		return nil
	}
	return []Node{n.Arguments}
}

// Dump returns "<name>(<args>)".
func (n *FunctionNode) Dump() string {
	if n.Arguments == nil {
		return n.Name + "()"
	}
	return n.Name + "(" + n.Arguments.Dump() + ")"
}

// String returns the node tree representation.
func (n *FunctionNode) String() string {
	return formatNodeTree("FunctionNode", fmt.Sprintf("name: '%s'", n.Name), n.children())
}

// AttrAccessType distinguishes property reads, method calls, and array indexing.
//
// PHP equivalent: GetAttrNode::PROPERTY_CALL, METHOD_CALL, ARRAY_CALL.
type AttrAccessType int

const (
	// PropertyCall reads an object property (foo.bar or foo?.bar).
	PropertyCall AttrAccessType = 1
	// MethodCall invokes an object method (foo.bar() or foo?.bar()).
	MethodCall AttrAccessType = 2
	// ArrayCall indexes into an array, map, string, or ArrayAccess (foo[0] or foo?.[0]).
	ArrayCall AttrAccessType = 3
)

// GetAttrNode represents property access, method call, or array/subscript indexing.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Node\GetAttrNode.
type GetAttrNode struct {
	Target         Node
	Attribute      Node
	Arguments      *ArgumentsNode
	Type           AttrAccessType
	IsNullSafe     bool
	IsNullCoalesce bool
}

func (*GetAttrNode) nodeMarker() {}
func (n *GetAttrNode) children() []Node {
	out := []Node{n.Target, n.Attribute}
	if n.Arguments != nil && len(n.Arguments.Args) > 0 {
		out = append(out, n.Arguments)
	}
	return out
}

// Dump formats the property, method, or array access expression.
func (n *GetAttrNode) Dump() string {
	target := n.Target.Dump()
	if cn, ok := n.Target.(*ConstantNode); ok && !isArrayLikeValue(cn.Value) {
		target = "(" + target + ")"
	}
	nullSafeProp := false
	if cn, ok := n.Attribute.(*ConstantNode); ok && cn.IsNullSafe {
		nullSafeProp = true
	}

	switch n.Type {
	case PropertyCall:
		op := "."
		if nullSafeProp {
			op = "?."
		}
		return target + op + n.Attribute.Dump()
	case MethodCall:
		op := "."
		if nullSafeProp {
			op = "?."
		}
		args := ""
		if n.Arguments != nil {
			args = n.Arguments.Dump()
		}
		return target + op + n.Attribute.Dump() + "(" + args + ")"
	case ArrayCall:
		op := "["
		if n.IsNullSafe {
			op = "?.["
		}
		return target + op + n.Attribute.Dump() + "]"
	default:
		return target
	}
}

// String returns the node tree representation.
func (n *GetAttrNode) String() string {
	attrs := fmt.Sprintf("type: %d, is_null_coalesce: %t, is_null_safe: %t", n.Type, n.IsNullCoalesce, n.IsNullSafe)
	return formatNodeTree("GetAttrNode", attrs, n.children())
}

func dumpConstantValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if math.IsInf(x, 1) {
			return "INF"
		}
		if math.IsInf(x, -1) {
			return "-INF"
		}
		if math.IsNaN(x) {
			return "NAN"
		}
		s := strconv.FormatFloat(x, 'G', 17, 64)
		// Ensure floats that are whole numbers keep a decimal point like PHP's var_export(1.0) => "1.0".
		if !strings.ContainsAny(s, ".eE") {
			s += ".0"
		}
		return s
	case string:
		return dumpQuotedString(x)
	case []any:
		parts := make([]string, len(x))
		for i, el := range x {
			parts[i] = dumpConstantValue(el)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	default:
		return dumpQuotedString(fmt.Sprint(x))
	}
}

func dumpQuotedString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case 0:
			b.WriteString(`\000`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\v':
			b.WriteString(`\v`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			b.WriteByte(s[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}

func formatNodeAttr(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		return "'" + strings.ReplaceAll(x, "'", `\'`) + "'"
	default:
		return fmt.Sprint(x)
	}
}

type boundedBuilder struct {
	b     strings.Builder
	limit int
}

func (bb *boundedBuilder) remaining() int {
	rem := bb.limit - bb.b.Len()
	if rem < 0 {
		return 0
	}
	return rem
}

func (bb *boundedBuilder) writeString(s string) {
	rem := bb.remaining()
	if rem == 0 || len(s) == 0 {
		return
	}
	if len(s) > rem {
		s = s[:rem]
	}
	bb.b.WriteString(s)
}

func (bb *boundedBuilder) writeByte(c byte) {
	if bb.remaining() == 0 {
		return
	}
	bb.b.WriteByte(c)
}

func (bb *boundedBuilder) writeIndent(level int) {
	for range level {
		if bb.remaining() == 0 {
			return
		}
		bb.writeString("    ")
	}
}

func formatNodeTree(name, attrs string, children []Node) string {
	const maxFormatBytes = 64 * 1024
	bb := &boundedBuilder{limit: maxFormatBytes}
	formatNodeTreeBounded(bb, name, attrs, children, 0)
	return bb.b.String()
}

// dumpBounded renders node in expression syntax up to at most limit bytes so
// error diagnostics never allocate unbounded strings on deep or wide trees.
func dumpBounded(node Node, limit int) string {
	bb := &boundedBuilder{limit: limit}
	dumpNodeBounded(bb, node, 0)
	return bb.b.String()
}

func dumpNodeBounded(bb *boundedBuilder, node Node, depth int) {
	if bb.remaining() == 0 || isNilNode(node) || depth > 64 {
		return
	}
	switch n := node.(type) {
	case *ConstantNode:
		bb.writeString(dumpConstantBounded(n, bb.remaining()))
	case *NameNode:
		bb.writeString(n.Name)
	case *NullCoalescedNameNode:
		bb.writeString(n.Name)
	case *UnaryNode:
		bb.writeByte('(')
		bb.writeString(n.Operator)
		if n.Operator == "not" {
			bb.writeByte(' ')
		}
		dumpNodeBounded(bb, n.Node, depth+1)
		bb.writeByte(')')
	case *BinaryNode:
		bb.writeByte('(')
		dumpNodeBounded(bb, n.Left, depth+1)
		bb.writeByte(' ')
		bb.writeString(n.Operator)
		bb.writeByte(' ')
		dumpNodeBounded(bb, n.Right, depth+1)
		bb.writeByte(')')
	case *ConditionalNode:
		bb.writeByte('(')
		dumpNodeBounded(bb, n.Condition, depth+1)
		if n.IsShortTernary {
			bb.writeString(" ?: ")
		} else {
			bb.writeString(" ? ")
			dumpNodeBounded(bb, n.TrueExpr, depth+1)
			bb.writeString(" : ")
		}
		dumpNodeBounded(bb, n.FalseExpr, depth+1)
		bb.writeByte(')')
	case *NullCoalesceNode:
		bb.writeByte('(')
		dumpNodeBounded(bb, n.Left, depth+1)
		bb.writeString(" ?? ")
		dumpNodeBounded(bb, n.Right, depth+1)
		bb.writeByte(')')
	case *ArrayNode:
		if n.isHash() {
			bb.writeByte('{')
			for i, el := range n.Elements {
				if i > 0 {
					bb.writeString(", ")
				}
				dumpNodeBounded(bb, el.Key, depth+1)
				bb.writeString(": ")
				dumpNodeBounded(bb, el.Value, depth+1)
				if bb.remaining() == 0 {
					break
				}
			}
			bb.writeByte('}')
		} else {
			bb.writeByte('[')
			for i, el := range n.Elements {
				if i > 0 {
					bb.writeString(", ")
				}
				dumpNodeBounded(bb, el.Value, depth+1)
				if bb.remaining() == 0 {
					break
				}
			}
			bb.writeByte(']')
		}
	case *ArgumentsNode:
		for i, a := range n.Args {
			if i > 0 {
				bb.writeString(", ")
			}
			dumpNodeBounded(bb, a, depth+1)
			if bb.remaining() == 0 {
				break
			}
		}
	case *FunctionNode:
		bb.writeString(n.Name)
		bb.writeByte('(')
		if n.Arguments != nil {
			dumpNodeBounded(bb, n.Arguments, depth+1)
		}
		bb.writeByte(')')
	case *GetAttrNode:
		dumpNodeBounded(bb, n.Target, depth+1)
		switch n.Type {
		case PropertyCall:
			if cn, ok := n.Attribute.(*ConstantNode); ok && cn != nil && cn.IsNullSafe {
				bb.writeString("?.")
			} else {
				bb.writeByte('.')
			}
			dumpNodeBounded(bb, n.Attribute, depth+1)
		case MethodCall:
			if cn, ok := n.Attribute.(*ConstantNode); ok && cn != nil && cn.IsNullSafe {
				bb.writeString("?.")
			} else {
				bb.writeByte('.')
			}
			dumpNodeBounded(bb, n.Attribute, depth+1)
			bb.writeByte('(')
			if n.Arguments != nil {
				dumpNodeBounded(bb, n.Arguments, depth+1)
			}
			bb.writeByte(')')
		case ArrayCall:
			if n.IsNullSafe {
				bb.writeString("?.[")
			} else {
				bb.writeByte('[')
			}
			dumpNodeBounded(bb, n.Attribute, depth+1)
			bb.writeByte(']')
		}
	}
}

func dumpConstantBounded(n *ConstantNode, maxBytes int) string {
	if s, ok := n.Value.(string); ok {
		if n.IsIdentifier {
			if len(s) > maxBytes {
				return s[:maxBytes]
			}
			return s
		}
		if len(s) > maxBytes {
			s = s[:maxBytes]
		}
		return dumpQuotedString(s)
	}
	return n.Dump()
}

func formatNodeTreeBounded(bb *boundedBuilder, name, attrs string, children []Node, indent int) {
	if bb.remaining() == 0 {
		return
	}
	bb.writeIndent(indent)
	bb.writeString(name)
	bb.writeByte('(')
	bb.writeString(attrs)
	if len(children) == 0 {
		bb.writeByte(')')
		return
	}
	bb.writeByte('\n')
	for _, child := range children {
		if isNilNode(child) {
			continue
		}
		if bb.remaining() == 0 {
			return
		}
		switch c := child.(type) {
		case *ConstantNode:
			formatNodeTreeBounded(bb, "ConstantNode", fmt.Sprintf("value: %s", formatNodeAttr(c.Value)), nil, indent+1)
		case *NameNode:
			formatNodeTreeBounded(bb, "NameNode", fmt.Sprintf("name: '%s'", c.Name), nil, indent+1)
		case *NullCoalescedNameNode:
			formatNodeTreeBounded(bb, "NullCoalescedNameNode", fmt.Sprintf("name: '%s'", c.Name), nil, indent+1)
		case *UnaryNode:
			formatNodeTreeBounded(bb, "UnaryNode", fmt.Sprintf("operator: '%s'", c.Operator), c.children(), indent+1)
		case *BinaryNode:
			formatNodeTreeBounded(bb, "BinaryNode", fmt.Sprintf("operator: '%s'", c.Operator), c.children(), indent+1)
		case *ConditionalNode:
			formatNodeTreeBounded(bb, "ConditionalNode", "", c.children(), indent+1)
		case *NullCoalesceNode:
			formatNodeTreeBounded(bb, "NullCoalesceNode", "", c.children(), indent+1)
		case *ArrayNode:
			formatNodeTreeBounded(bb, "ArrayNode", "", c.children(), indent+1)
		case *ArgumentsNode:
			formatNodeTreeBounded(bb, "ArgumentsNode", "", c.Args, indent+1)
		case *FunctionNode:
			formatNodeTreeBounded(bb, "FunctionNode", fmt.Sprintf("name: '%s'", c.Name), c.children(), indent+1)
		case *GetAttrNode:
			gaAttrs := fmt.Sprintf("type: %d, is_null_coalesce: %t, is_null_safe: %t", c.Type, c.IsNullCoalesce, c.IsNullSafe)
			formatNodeTreeBounded(bb, "GetAttrNode", gaAttrs, c.children(), indent+1)
		}
		bb.writeByte('\n')
	}
	bb.writeIndent(indent)
	bb.writeByte(')')
}

// isNilNode reports whether node is untyped nil or a typed-nil concrete AST
// node pointer, preventing dereference panics on manually constructed ASTs.
func isNilNode(node Node) bool {
	if node == nil {
		return true
	}
	switch n := node.(type) {
	case *ConstantNode:
		return n == nil
	case *NameNode:
		return n == nil
	case *NullCoalescedNameNode:
		return n == nil
	case *UnaryNode:
		return n == nil
	case *BinaryNode:
		return n == nil
	case *ConditionalNode:
		return n == nil
	case *NullCoalesceNode:
		return n == nil
	case *ArrayNode:
		return n == nil
	case *ArgumentsNode:
		return n == nil
	case *FunctionNode:
		return n == nil
	case *GetAttrNode:
		return n == nil
	default:
		return false
	}
}

func validateConstantNodeValue(v any) (any, error) {
	v = unwrapTypedNil(v)
	if v == nil {
		return nil, nil
	}
	nv := normalizeNumber(v)
	switch nv.(type) {
	case bool, int64, float64, string:
		return nv, nil
	default:
		return nil, newRuntimeError(ErrInvalidConfig, "ConstantNode holds unsupported non-scalar value type %T", v)
	}
}

// cloneNodeChecked returns an independent deep copy of root while enforcing
// typed-nil safety, cycle detection, depth/node bounds, and scalar constant
// immutability. Preserves short-ternary condition sharing without expanding
// DAGs exponentially.
func cloneNodeChecked(root Node) (Node, error) {
	if isNilNode(root) {
		return nil, newRuntimeError(ErrInvalidConfig, "parsed expression AST is nil")
	}
	st := &cloneState{
		memo:     make(map[Node]Node),
		visiting: make(map[Node]bool),
		maxDepth: maxAllowedNestingDepth + 64,
		maxNodes: maxAllowedNodes,
	}
	return st.clone(root, 1)
}

type cloneState struct {
	memo     map[Node]Node
	visiting map[Node]bool
	nodes    int
	maxDepth int
	maxNodes int
}

func (st *cloneState) clone(node Node, depth int) (Node, error) {
	if isNilNode(node) {
		return nil, newRuntimeError(ErrInvalidConfig, "AST contains nil node")
	}
	if depth > st.maxDepth {
		return nil, newRuntimeError(ErrLimitExceeded, "AST depth exceeds maximum allowed cloning depth")
	}
	if st.visiting[node] {
		return nil, newRuntimeError(ErrInvalidConfig, "parsed expression AST contains a cycle")
	}
	if existing, ok := st.memo[node]; ok {
		return existing, nil
	}
	st.nodes++
	if st.nodes > st.maxNodes {
		return nil, newRuntimeError(ErrLimitExceeded, "AST node count exceeds maximum allowed limit")
	}

	st.visiting[node] = true
	defer delete(st.visiting, node)

	switch n := node.(type) {
	case *ConstantNode:
		val, err := validateConstantNodeValue(n.Value)
		if err != nil {
			return nil, err
		}
		cp := &ConstantNode{
			Value:        val,
			IsIdentifier: n.IsIdentifier,
			IsNullSafe:   n.IsNullSafe,
		}
		st.memo[node] = cp
		return cp, nil
	case *NameNode:
		cp := &NameNode{Name: n.Name}
		st.memo[node] = cp
		return cp, nil
	case *NullCoalescedNameNode:
		cp := &NullCoalescedNameNode{Name: n.Name}
		st.memo[node] = cp
		return cp, nil
	case *UnaryNode:
		child, err := st.clone(n.Node, depth+1)
		if err != nil {
			return nil, err
		}
		cp := &UnaryNode{Operator: n.Operator, Node: child}
		st.memo[node] = cp
		return cp, nil
	case *BinaryNode:
		left, err := st.clone(n.Left, depth+1)
		if err != nil {
			return nil, err
		}
		right, err := st.clone(n.Right, depth+1)
		if err != nil {
			return nil, err
		}
		cp := &BinaryNode{Operator: n.Operator, Left: left, Right: right}
		st.memo[node] = cp
		return cp, nil
	case *ConditionalNode:
		cond, err := st.clone(n.Condition, depth+1)
		if err != nil {
			return nil, err
		}
		var trueExpr Node
		if n.IsShortTernary {
			trueExpr = cond
		} else {
			trueExpr, err = st.clone(n.TrueExpr, depth+1)
			if err != nil {
				return nil, err
			}
		}
		falseExpr, err := st.clone(n.FalseExpr, depth+1)
		if err != nil {
			return nil, err
		}
		cp := &ConditionalNode{
			Condition:      cond,
			TrueExpr:       trueExpr,
			FalseExpr:      falseExpr,
			IsShortTernary: n.IsShortTernary,
		}
		st.memo[node] = cp
		return cp, nil
	case *NullCoalesceNode:
		left, err := st.clone(n.Left, depth+1)
		if err != nil {
			return nil, err
		}
		right, err := st.clone(n.Right, depth+1)
		if err != nil {
			return nil, err
		}
		cp := &NullCoalesceNode{Left: left, Right: right}
		st.memo[node] = cp
		return cp, nil
	case *ArrayNode:
		cp := &ArrayNode{index: n.index}
		if len(n.Elements) > 0 {
			cp.Elements = make([]ArrayElement, len(n.Elements))
			for i, el := range n.Elements {
				k, err := st.clone(el.Key, depth+1)
				if err != nil {
					return nil, err
				}
				v, err := st.clone(el.Value, depth+1)
				if err != nil {
					return nil, err
				}
				cp.Elements[i] = ArrayElement{Key: k, Value: v}
			}
		}
		st.memo[node] = cp
		return cp, nil
	case *ArgumentsNode:
		cp := &ArgumentsNode{}
		if len(n.Args) > 0 {
			cp.Args = make([]Node, len(n.Args))
			for i, a := range n.Args {
				ca, err := st.clone(a, depth+1)
				if err != nil {
					return nil, err
				}
				cp.Args[i] = ca
			}
		}
		st.memo[node] = cp
		return cp, nil
	case *FunctionNode:
		cp := &FunctionNode{Name: n.Name}
		if n.Arguments != nil {
			clonedArgs, err := st.clone(n.Arguments, depth+1)
			if err != nil {
				return nil, err
			}
			argsNode, ok := clonedArgs.(*ArgumentsNode)
			if !ok {
				return nil, newRuntimeError(ErrInvalidConfig, "FunctionNode arguments has invalid type")
			}
			cp.Arguments = argsNode
		}
		st.memo[node] = cp
		return cp, nil
	case *GetAttrNode:
		target, err := st.clone(n.Target, depth+1)
		if err != nil {
			return nil, err
		}
		attr, err := st.clone(n.Attribute, depth+1)
		if err != nil {
			return nil, err
		}
		cp := &GetAttrNode{
			Target:         target,
			Attribute:      attr,
			Type:           n.Type,
			IsNullSafe:     n.IsNullSafe,
			IsNullCoalesce: n.IsNullCoalesce,
		}
		if n.Arguments != nil {
			clonedArgs, err := st.clone(n.Arguments, depth+1)
			if err != nil {
				return nil, err
			}
			argsNode, ok := clonedArgs.(*ArgumentsNode)
			if !ok {
				return nil, newRuntimeError(ErrInvalidConfig, "GetAttrNode arguments has invalid type")
			}
			cp.Arguments = argsNode
		}
		st.memo[node] = cp
		return cp, nil
	default:
		return nil, newRuntimeError(ErrInvalidConfig, "unsupported AST node type %T", node)
	}
}

// validateAST checks structural integrity, cycle freedom, depth, node count,
// and function allow-list on manually constructed or foreign AST trees before
// evaluation.
func validateAST(root Node, limits Limits, functions map[string]FunctionFunc) error {
	if isNilNode(root) {
		return newRuntimeError(ErrInvalidConfig, "parsed expression AST is nil")
	}

	const (
		stateVisiting = 1
		stateVisited  = 2
	)
	type frame struct {
		node     Node
		depth    int
		expanded bool
	}

	stack := []frame{{node: root, depth: 1}}
	state := make(map[Node]uint8)
	maxSeenDepth := make(map[Node]int)
	nodeCount := 0

	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if f.expanded {
			state[f.node] = stateVisited
			continue
		}

		if f.depth > limits.MaxNestingDepth {
			return newRuntimeError(ErrLimitExceeded, "AST depth exceeds maximum nesting level of %d", limits.MaxNestingDepth)
		}

		if state[f.node] == stateVisiting {
			return newRuntimeError(ErrInvalidConfig, "parsed expression AST contains a cycle")
		}
		if prevDepth, ok := maxSeenDepth[f.node]; ok && prevDepth >= f.depth {
			continue
		}

		if _, counted := maxSeenDepth[f.node]; !counted {
			nodeCount++
			if nodeCount > limits.MaxNodes {
				return newRuntimeError(ErrLimitExceeded, "AST node count exceeds maximum of %d", limits.MaxNodes)
			}
		}
		maxSeenDepth[f.node] = f.depth
		state[f.node] = stateVisiting

		// Validate node shape & required non-nil children.
		if isNilNode(f.node) {
			return newRuntimeError(ErrInvalidConfig, "parsed expression AST contains nil node")
		}
		switch n := f.node.(type) {
		case *ConstantNode:
			if _, err := validateConstantNodeValue(n.Value); err != nil {
				return err
			}
		case *NameNode, *NullCoalescedNameNode:
		case *UnaryNode:
			if isNilNode(n.Node) {
				return newRuntimeError(ErrInvalidConfig, "UnaryNode has nil operand")
			}
		case *BinaryNode:
			if isNilNode(n.Left) || isNilNode(n.Right) {
				return newRuntimeError(ErrInvalidConfig, "BinaryNode has nil operand")
			}
		case *ConditionalNode:
			if isNilNode(n.Condition) || isNilNode(n.FalseExpr) || (!n.IsShortTernary && isNilNode(n.TrueExpr)) {
				return newRuntimeError(ErrInvalidConfig, "ConditionalNode has nil branch")
			}
		case *NullCoalesceNode:
			if isNilNode(n.Left) || isNilNode(n.Right) {
				return newRuntimeError(ErrInvalidConfig, "NullCoalesceNode has nil operand")
			}
		case *ArrayNode:
			for _, el := range n.Elements {
				if isNilNode(el.Key) || isNilNode(el.Value) {
					return newRuntimeError(ErrInvalidConfig, "ArrayNode element has nil key or value")
				}
			}
		case *ArgumentsNode:
			for _, a := range n.Args {
				if isNilNode(a) {
					return newRuntimeError(ErrInvalidConfig, "ArgumentsNode has nil argument")
				}
			}
		case *FunctionNode:
			if functions != nil {
				if _, ok := functions[n.Name]; !ok {
					return NewSyntaxError(fmt.Sprintf(`The function "%s" does not exist.`, n.Name), 0, "", "", nil)
				}
			}
		case *GetAttrNode:
			if isNilNode(n.Target) || isNilNode(n.Attribute) {
				return newRuntimeError(ErrInvalidConfig, "GetAttrNode has nil target or attribute")
			}
			if n.Type != PropertyCall && n.Type != MethodCall && n.Type != ArrayCall {
				return newRuntimeError(ErrInvalidConfig, "GetAttrNode has invalid access type %d", n.Type)
			}
		default:
			return newRuntimeError(ErrInvalidConfig, "unsupported AST node type %T", f.node)
		}

		stack = append(stack, frame{node: f.node, depth: f.depth, expanded: true})
		for _, child := range f.node.children() {
			if child != nil {
				stack = append(stack, frame{node: child, depth: f.depth + 1})
			}
		}
	}

	return nil
}
