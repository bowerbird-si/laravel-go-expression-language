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
	return formatNodeTree("ConditionalNode", "", []Node{n.Condition, n.TrueExpr, n.FalseExpr})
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

// Dump formats the array or hash literal.
func (n *ArrayNode) Dump() string {
	isList := true
	for i, el := range n.Elements {
		cn, ok := el.Key.(*ConstantNode)
		if !ok {
			isList = false
			break
		}
		iv, ok := cn.Value.(int64)
		if !ok || iv != int64(i) {
			isList = false
			break
		}
	}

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

func formatNodeTree(name, attrs string, children []Node) string {
	if len(children) == 0 {
		return fmt.Sprintf("%s(%s)", name, attrs)
	}
	var b strings.Builder
	b.WriteString(name)
	b.WriteByte('(')
	b.WriteString(attrs)
	b.WriteByte('\n')
	for _, child := range children {
		if child == nil {
			continue
		}
		for _, line := range strings.Split(child.String(), "\n") {
			b.WriteString("    ")
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	b.WriteByte(')')
	return b.String()
}
