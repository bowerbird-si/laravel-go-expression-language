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
	const maxFormatBytes = 64 * 1024
	var b strings.Builder
	formatNodeTreeBounded(&b, name, attrs, children, 0, maxFormatBytes)
	return b.String()
}

func formatNodeTreeBounded(b *strings.Builder, name, attrs string, children []Node, indent, limit int) {
	if b.Len() >= limit {
		return
	}
	writeIndent := func(level int) {
		for range level {
			b.WriteString("    ")
		}
	}
	writeIndent(indent)
	b.WriteString(name)
	b.WriteByte('(')
	b.WriteString(attrs)
	if len(children) == 0 {
		b.WriteByte(')')
		return
	}
	b.WriteByte('\n')
	for _, child := range children {
		if child == nil {
			continue
		}
		if b.Len() >= limit {
			writeIndent(indent + 1)
			b.WriteString("...(truncated)\n")
			break
		}
		switch c := child.(type) {
		case *ConstantNode:
			formatNodeTreeBounded(b, "ConstantNode", fmt.Sprintf("value: %s", formatNodeAttr(c.Value)), nil, indent+1, limit)
		case *NameNode:
			formatNodeTreeBounded(b, "NameNode", fmt.Sprintf("name: '%s'", c.Name), nil, indent+1, limit)
		case *NullCoalescedNameNode:
			formatNodeTreeBounded(b, "NullCoalescedNameNode", fmt.Sprintf("name: '%s'", c.Name), nil, indent+1, limit)
		case *UnaryNode:
			formatNodeTreeBounded(b, "UnaryNode", fmt.Sprintf("operator: '%s'", c.Operator), c.children(), indent+1, limit)
		case *BinaryNode:
			formatNodeTreeBounded(b, "BinaryNode", fmt.Sprintf("operator: '%s'", c.Operator), c.children(), indent+1, limit)
		case *ConditionalNode:
			formatNodeTreeBounded(b, "ConditionalNode", "", c.children(), indent+1, limit)
		case *NullCoalesceNode:
			formatNodeTreeBounded(b, "NullCoalesceNode", "", c.children(), indent+1, limit)
		case *ArrayNode:
			formatNodeTreeBounded(b, "ArrayNode", "", c.children(), indent+1, limit)
		case *ArgumentsNode:
			formatNodeTreeBounded(b, "ArgumentsNode", "", c.Args, indent+1, limit)
		case *FunctionNode:
			formatNodeTreeBounded(b, "FunctionNode", fmt.Sprintf("name: '%s'", c.Name), c.children(), indent+1, limit)
		case *GetAttrNode:
			gaAttrs := fmt.Sprintf("type: %d, is_null_coalesce: %t, is_null_safe: %t", c.Type, c.IsNullCoalesce, c.IsNullSafe)
			formatNodeTreeBounded(b, "GetAttrNode", gaAttrs, c.children(), indent+1, limit)
		}
		b.WriteByte('\n')
	}
	writeIndent(indent)
	b.WriteByte(')')
}

// cloneNode returns an independent deep copy of root so external callers cannot
// mutate cached ASTs across requests. Preserves short-ternary condition sharing
// without expanding DAGs exponentially.
func cloneNode(root Node) Node {
	if root == nil {
		return nil
	}
	memo := make(map[Node]Node)
	return cloneNodeMemo(root, memo, 0, maxAllowedNestingDepth+64)
}

func cloneNodeMemo(node Node, memo map[Node]Node, depth, maxDepth int) Node {
	if node == nil || depth > maxDepth {
		return nil
	}
	if existing, ok := memo[node]; ok {
		return existing
	}
	switch n := node.(type) {
	case *ConstantNode:
		cp := &ConstantNode{
			Value:        n.Value,
			IsIdentifier: n.IsIdentifier,
			IsNullSafe:   n.IsNullSafe,
		}
		memo[node] = cp
		return cp
	case *NameNode:
		cp := &NameNode{Name: n.Name}
		memo[node] = cp
		return cp
	case *NullCoalescedNameNode:
		cp := &NullCoalescedNameNode{Name: n.Name}
		memo[node] = cp
		return cp
	case *UnaryNode:
		cp := &UnaryNode{Operator: n.Operator}
		memo[node] = cp
		cp.Node = cloneNodeMemo(n.Node, memo, depth+1, maxDepth)
		return cp
	case *BinaryNode:
		cp := &BinaryNode{Operator: n.Operator}
		memo[node] = cp
		cp.Left = cloneNodeMemo(n.Left, memo, depth+1, maxDepth)
		cp.Right = cloneNodeMemo(n.Right, memo, depth+1, maxDepth)
		return cp
	case *ConditionalNode:
		cp := &ConditionalNode{IsShortTernary: n.IsShortTernary}
		memo[node] = cp
		cp.Condition = cloneNodeMemo(n.Condition, memo, depth+1, maxDepth)
		if n.IsShortTernary {
			cp.TrueExpr = cp.Condition
		} else {
			cp.TrueExpr = cloneNodeMemo(n.TrueExpr, memo, depth+1, maxDepth)
		}
		cp.FalseExpr = cloneNodeMemo(n.FalseExpr, memo, depth+1, maxDepth)
		return cp
	case *NullCoalesceNode:
		cp := &NullCoalesceNode{}
		memo[node] = cp
		cp.Left = cloneNodeMemo(n.Left, memo, depth+1, maxDepth)
		cp.Right = cloneNodeMemo(n.Right, memo, depth+1, maxDepth)
		return cp
	case *ArrayNode:
		cp := &ArrayNode{index: n.index}
		memo[node] = cp
		if len(n.Elements) > 0 {
			cp.Elements = make([]ArrayElement, len(n.Elements))
			for i, el := range n.Elements {
				cp.Elements[i] = ArrayElement{
					Key:   cloneNodeMemo(el.Key, memo, depth+1, maxDepth),
					Value: cloneNodeMemo(el.Value, memo, depth+1, maxDepth),
				}
			}
		}
		return cp
	case *ArgumentsNode:
		cp := &ArgumentsNode{}
		memo[node] = cp
		if len(n.Args) > 0 {
			cp.Args = make([]Node, len(n.Args))
			for i, a := range n.Args {
				cp.Args[i] = cloneNodeMemo(a, memo, depth+1, maxDepth)
			}
		}
		return cp
	case *FunctionNode:
		cp := &FunctionNode{Name: n.Name}
		memo[node] = cp
		if n.Arguments != nil {
			cp.Arguments = cloneNodeMemo(n.Arguments, memo, depth+1, maxDepth).(*ArgumentsNode)
		}
		return cp
	case *GetAttrNode:
		cp := &GetAttrNode{
			Type:           n.Type,
			IsNullSafe:     n.IsNullSafe,
			IsNullCoalesce: n.IsNullCoalesce,
		}
		memo[node] = cp
		cp.Target = cloneNodeMemo(n.Target, memo, depth+1, maxDepth)
		cp.Attribute = cloneNodeMemo(n.Attribute, memo, depth+1, maxDepth)
		if n.Arguments != nil {
			cp.Arguments = cloneNodeMemo(n.Arguments, memo, depth+1, maxDepth).(*ArgumentsNode)
		}
		return cp
	default:
		return nil
	}
}

// validateAST checks structural integrity, cycle freedom, depth, node count,
// and function allow-list on manually constructed or foreign AST trees before
// evaluation.
func validateAST(root Node, limits Limits, functions map[string]FunctionFunc) error {
	if root == nil {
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
		switch n := f.node.(type) {
		case *ConstantNode, *NameNode, *NullCoalescedNameNode:
		case *UnaryNode:
			if n.Node == nil {
				return newRuntimeError(ErrInvalidConfig, "UnaryNode has nil operand")
			}
		case *BinaryNode:
			if n.Left == nil || n.Right == nil {
				return newRuntimeError(ErrInvalidConfig, "BinaryNode has nil operand")
			}
		case *ConditionalNode:
			if n.Condition == nil || n.FalseExpr == nil || (!n.IsShortTernary && n.TrueExpr == nil) {
				return newRuntimeError(ErrInvalidConfig, "ConditionalNode has nil branch")
			}
		case *NullCoalesceNode:
			if n.Left == nil || n.Right == nil {
				return newRuntimeError(ErrInvalidConfig, "NullCoalesceNode has nil operand")
			}
		case *ArrayNode:
			for _, el := range n.Elements {
				if el.Key == nil || el.Value == nil {
					return newRuntimeError(ErrInvalidConfig, "ArrayNode element has nil key or value")
				}
			}
		case *ArgumentsNode:
			for _, a := range n.Args {
				if a == nil {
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
			if n.Target == nil || n.Attribute == nil {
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
