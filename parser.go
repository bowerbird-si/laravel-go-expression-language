// Ported from symfony/expression-language v8.2.1 (commit 74b50338bb8c8bf6399eccd60990d758541a9efb, MIT).

package expressionlanguage

import (
	"fmt"
	"slices"
	"sort"
)

// ParseFlags controls validation during parsing and linting.
//
// PHP equivalent: Parser::IGNORE_* bitmask constants.
type ParseFlags uint

const (
	// IgnoreUnknownVariables allows expressions referencing variable names
	// not present in the declared names list.
	//
	// PHP equivalent: Parser::IGNORE_UNKNOWN_VARIABLES.
	IgnoreUnknownVariables ParseFlags = 1 << iota

	// IgnoreUnknownFunctions allows expressions calling functions not
	// registered on the engine.
	//
	// PHP equivalent: Parser::IGNORE_UNKNOWN_FUNCTIONS.
	IgnoreUnknownFunctions
)

type associativity int

const (
	assocLeft associativity = iota + 1
	assocRight
)

type binaryOpInfo struct {
	precedence int
	assoc      associativity
}

var unaryOperators = map[string]int{
	"not": 50,
	"!":   50,
	"-":   500,
	"+":   500,
	"~":   500,
}

var binaryOperators = map[string]binaryOpInfo{
	"or":          {10, assocLeft},
	"||":          {10, assocLeft},
	"xor":         {12, assocLeft},
	"and":         {15, assocLeft},
	"&&":          {15, assocLeft},
	"|":           {16, assocLeft},
	"^":           {17, assocLeft},
	"&":           {18, assocLeft},
	"==":          {20, assocLeft},
	"===":         {20, assocLeft},
	"!=":          {20, assocLeft},
	"!==":         {20, assocLeft},
	"<":           {20, assocLeft},
	">":           {20, assocLeft},
	">=":          {20, assocLeft},
	"<=":          {20, assocLeft},
	"not in":      {20, assocLeft},
	"in":          {20, assocLeft},
	"contains":    {20, assocLeft},
	"starts with": {20, assocLeft},
	"ends with":   {20, assocLeft},
	"matches":     {20, assocLeft},
	"..":          {25, assocLeft},
	"<<":          {25, assocLeft},
	">>":          {25, assocLeft},
	"+":           {30, assocLeft},
	"-":           {30, assocLeft},
	"~":           {40, assocLeft},
	"*":           {60, assocLeft},
	"/":           {60, assocLeft},
	"%":           {60, assocLeft},
	"**":          {200, assocRight},
}

// Parser converts a [*TokenStream] into an immutable AST [Node] using
// precedence climbing. A Parser is safe for concurrent use across goroutines:
// per-parse state lives in an internal parseState value.
//
// PHP equivalent: Symfony\Component\ExpressionLanguage\Parser.
type Parser struct {
	functions       map[string]struct{}
	functionNames   []string
	maxNestingDepth int
	maxNodes        int
}

// NewParser constructs a [*Parser] recognizing the given function names with
// [DefaultLimits].
func NewParser(functionNames []string) *Parser {
	p, _ := NewParserWithLimits(functionNames, DefaultLimits())
	return p
}

// NewParserWithLimits constructs a [*Parser] bounded by limits.
func NewParserWithLimits(functionNames []string, limits Limits) (*Parser, error) {
	norm, err := limits.normalize()
	if err != nil {
		return nil, err
	}
	fnSet := make(map[string]struct{}, len(functionNames))
	sorted := make([]string, 0, len(functionNames))
	for _, name := range functionNames {
		if _, dup := fnSet[name]; !dup {
			fnSet[name] = struct{}{}
			sorted = append(sorted, name)
		}
	}
	sort.Strings(sorted)
	return &Parser{
		functions:       fnSet,
		functionNames:   sorted,
		maxNestingDepth: norm.MaxNestingDepth,
		maxNodes:        norm.MaxNodes,
	}, nil
}

// Parse converts stream into an AST [Node], validating variable names and
// registered functions according to flags.
//
// PHP equivalent: Parser::parse(TokenStream $stream, array $names = [], int $flags = 0).
func (p *Parser) Parse(stream *TokenStream, names []string, flags ParseFlags) (Node, error) {
	node, _, err := p.parseWithVariables(stream, names, nil, flags)
	return node, err
}

// Lint validates the syntax of stream without returning the AST.
//
// PHP equivalent: Parser::lint(TokenStream $stream, array $names = [], int $flags = 0).
func (p *Parser) Lint(stream *TokenStream, names []string, flags ParseFlags) error {
	_, _, err := p.parseWithVariables(stream, names, nil, flags)
	return err
}

// parseWithVariables parses stream and returns both the root node and the sorted
// list of variable names referenced by the expression.
// nameAliases maps expression variable name -> resolved evaluation key when provided.
func (p *Parser) parseWithVariables(stream *TokenStream, names []string, nameAliases map[string]string, flags ParseFlags) (Node, []string, error) {
	if stream == nil || len(stream.tokens) == 0 {
		return nil, nil, NewSyntaxError("Unexpected end of expression.", 1, "", "", nil)
	}
	if len(names)+len(nameAliases) > maxVariableNames {
		return nil, nil, newSyntaxErrorWithCause(
			fmt.Sprintf("Variable declaration count %d exceeds maximum allowed count of %d.", len(names)+len(nameAliases), maxVariableNames),
			0, "", "", nil, ErrLimitExceeded,
		)
	}
	totalNameBytes := 0
	for _, n := range names {
		totalNameBytes += len(n)
		if totalNameBytes > maxVariableNameBytes {
			return nil, nil, newSyntaxErrorWithCause(
				fmt.Sprintf("Variable declaration bytes exceed maximum allowed limit of %d.", maxVariableNameBytes),
				0, "", "", nil, ErrLimitExceeded,
			)
		}
	}
	for k, v := range nameAliases {
		totalNameBytes += len(k) + len(v)
		if totalNameBytes > maxVariableNameBytes {
			return nil, nil, newSyntaxErrorWithCause(
				fmt.Sprintf("Variable declaration bytes exceed maximum allowed limit of %d.", maxVariableNameBytes),
				0, "", "", nil, ErrLimitExceeded,
			)
		}
	}
	nameSet := make(map[string]struct{}, len(names)+len(nameAliases))
	proposals := make([]string, 0, len(names)+len(nameAliases))
	for _, n := range names {
		if _, ok := nameSet[n]; !ok {
			nameSet[n] = struct{}{}
			proposals = append(proposals, n)
		}
	}
	for exprName := range nameAliases {
		if _, ok := nameSet[exprName]; !ok {
			nameSet[exprName] = struct{}{}
			proposals = append(proposals, exprName)
		}
	}
	sort.Strings(proposals)

	st := &parseState{
		parser:      p,
		stream:      stream,
		nameSet:     nameSet,
		nameAliases: nameAliases,
		proposals:   proposals,
		flags:       flags,
		variables:   make(map[string]int),
	}

	node, err := st.parseExpression(0)
	if err != nil {
		return nil, nil, err
	}

	if !stream.IsEOF() {
		tok := stream.Current()
		return nil, nil, NewSyntaxError(
			fmt.Sprintf(`Unexpected token "%s" of value "%s".`, tok.Type, formatTokenValue(tok.Value)),
			tok.Cursor, stream.Expression(), "", nil,
		)
	}

	if err := st.checkDepth(node); err != nil {
		return nil, nil, err
	}

	vars := make([]string, 0, len(st.variables))
	for k := range st.variables {
		vars = append(vars, k)
	}
	sort.Strings(vars)

	return node, vars, nil
}

type parseState struct {
	parser       *Parser
	stream       *TokenStream
	nameSet      map[string]struct{}
	nameAliases  map[string]string
	proposals    []string
	flags        ParseFlags
	nestingLevel int
	nodeCount    int
	variables    map[string]int
}

func (s *parseState) enterNestingLevel() error {
	s.nestingLevel++
	if s.nestingLevel > s.parser.maxNestingDepth {
		return newSyntaxErrorWithCause(
			fmt.Sprintf("Expression is nested too deeply, the maximum nesting level is %d", s.parser.maxNestingDepth),
			s.stream.Current().Cursor, s.stream.Expression(), "", nil, ErrLimitExceeded,
		)
	}
	return nil
}

func (s *parseState) countNode() error {
	s.nodeCount++
	if s.nodeCount > s.parser.maxNodes {
		return newSyntaxErrorWithCause(
			fmt.Sprintf("Expression exceeds the maximum AST node count of %d.", s.parser.maxNodes),
			s.stream.Current().Cursor, s.stream.Expression(), "", nil, ErrLimitExceeded,
		)
	}
	return nil
}

func (s *parseState) parseExpression(precedence int) (Node, error) {
	savedLevel := s.nestingLevel
	if err := s.enterNestingLevel(); err != nil {
		return nil, err
	}
	defer func() { s.nestingLevel = savedLevel }()

	expr, err := s.getPrimary()
	if err != nil {
		return nil, err
	}

	tok := s.stream.Current()
	for tok.Type == TokenOperator {
		opName, ok := tok.Value.(string)
		if !ok {
			break
		}
		op, exists := binaryOperators[opName]
		if !exists || op.precedence < precedence {
			break
		}
		if err := s.enterNestingLevel(); err != nil {
			return nil, err
		}
		if err := s.stream.Next(); err != nil {
			return nil, err
		}

		nextPrec := op.precedence
		if op.assoc == assocLeft {
			nextPrec = op.precedence + 1
		}
		right, err := s.parseExpression(nextPrec)
		if err != nil {
			return nil, err
		}
		if err := s.countNode(); err != nil {
			return nil, err
		}
		expr = &BinaryNode{Operator: opName, Left: expr, Right: right}
		tok = s.stream.Current()
	}

	if precedence == 0 {
		s.nestingLevel = savedLevel + 1
		return s.parseConditionalExpression(expr)
	}
	return expr, nil
}

func (s *parseState) getPrimary() (Node, error) {
	tok := s.stream.Current()

	if tok.Type == TokenOperator {
		if opName, ok := tok.Value.(string); ok {
			if prec, exists := unaryOperators[opName]; exists {
				if err := s.stream.Next(); err != nil {
					return nil, err
				}
				operand, err := s.parseExpression(prec)
				if err != nil {
					return nil, err
				}
				if err := s.countNode(); err != nil {
					return nil, err
				}
				return s.parsePostfixExpression(&UnaryNode{Operator: opName, Node: operand})
			}
		}
	}

	if tok.Test(TokenPunctuation, "(") {
		if err := s.stream.Next(); err != nil {
			return nil, err
		}
		expr, err := s.parseExpression(0)
		if err != nil {
			return nil, err
		}
		if err := s.stream.Expect(TokenPunctuation, ")", "An opened parenthesis is not properly closed"); err != nil {
			return nil, err
		}
		return s.parsePostfixExpression(expr)
	}

	return s.parsePrimaryExpression()
}

func (s *parseState) parseConditionalExpression(expr Node) (Node, error) {
	for s.stream.Current().Test(TokenPunctuation, "??") {
		if err := s.enterNestingLevel(); err != nil {
			return nil, err
		}
		if err := s.stream.Next(); err != nil {
			return nil, err
		}
		expr2, err := s.parseExpression(0)
		if err != nil {
			return nil, err
		}
		// Mark GetAttrNode chain with IsNullCoalesce at parse time (stopping at
		// MethodCall, matching Symfony's NullCoalesceNode) so the AST stays
		// completely immutable during concurrent evaluation.
		markNullCoalesceChain(expr)
		if err := s.countNode(); err != nil {
			return nil, err
		}
		expr = &NullCoalesceNode{Left: expr, Right: expr2}
	}

	for s.stream.Current().Test(TokenPunctuation, "?") {
		if err := s.enterNestingLevel(); err != nil {
			return nil, err
		}
		if err := s.stream.Next(); err != nil {
			return nil, err
		}
		var expr2, expr3 Node
		isShort := false
		if !s.stream.Current().Test(TokenPunctuation, ":") {
			var err error
			expr2, err = s.parseExpression(0)
			if err != nil {
				return nil, err
			}
			if s.stream.Current().Test(TokenPunctuation, ":") {
				if err := s.stream.Next(); err != nil {
					return nil, err
				}
				expr3, err = s.parseExpression(0)
				if err != nil {
					return nil, err
				}
			} else {
				if err := s.countNode(); err != nil {
					return nil, err
				}
				expr3 = &ConstantNode{Value: nil}
			}
		} else {
			if err := s.stream.Next(); err != nil {
				return nil, err
			}
			expr2 = expr
			isShort = true
			var err error
			expr3, err = s.parseExpression(0)
			if err != nil {
				return nil, err
			}
		}

		if err := s.countNode(); err != nil {
			return nil, err
		}
		expr = &ConditionalNode{
			Condition:      expr,
			TrueExpr:       expr2,
			FalseExpr:      expr3,
			IsShortTernary: isShort,
		}
	}

	return expr, nil
}

// markNullCoalesceChain sets IsNullCoalesce on a chain of GetAttrNode nodes,
// stopping at MethodCall (matching Symfony's NullCoalesceNode::addNullCoalesceAttributeToGetAttrNodes).
func markNullCoalesceChain(node Node) {
	ga, ok := node.(*GetAttrNode)
	if !ok {
		return
	}
	ga.IsNullCoalesce = true
	if ga.Type != MethodCall {
		markNullCoalesceChain(ga.Target)
	}
}

func (s *parseState) parsePrimaryExpression() (Node, error) {
	tok := s.stream.Current()
	var node Node
	var err error

	switch tok.Type {
	case TokenName:
		if err := s.stream.Next(); err != nil {
			return nil, err
		}
		nameStr, _ := tok.Value.(string)
		switch nameStr {
		case "true", "TRUE":
			if err := s.countNode(); err != nil {
				return nil, err
			}
			return &ConstantNode{Value: true}, nil
		case "false", "FALSE":
			if err := s.countNode(); err != nil {
				return nil, err
			}
			return &ConstantNode{Value: false}, nil
		case "null", "NULL":
			if err := s.countNode(); err != nil {
				return nil, err
			}
			return &ConstantNode{Value: nil}, nil
		default:
			if s.stream.Current().Test(TokenPunctuation, "(") {
				if s.flags&IgnoreUnknownFunctions == 0 {
					if _, exists := s.parser.functions[nameStr]; !exists {
						return nil, NewSyntaxError(
							fmt.Sprintf(`The function "%s" does not exist.`, nameStr),
							tok.Cursor, s.stream.Expression(), nameStr, s.parser.functionNames,
						)
					}
				}
				args, err := s.parseArguments()
				if err != nil {
					return nil, err
				}
				if err := s.countNode(); err != nil {
					return nil, err
				}
				node = &FunctionNode{Name: nameStr, Arguments: args}
			} else {
				isNullCoalesced := s.stream.Current().Test(TokenPunctuation, "??")
				if _, seen := s.variables[nameStr]; !seen {
					if isNullCoalesced {
						s.variables[nameStr] = 0
					} else {
						s.variables[nameStr] = tok.Cursor
					}
				}

				resolvedName := nameStr
				if s.flags&IgnoreUnknownVariables == 0 {
					if _, valid := s.nameSet[nameStr]; !valid {
						if isNullCoalesced {
							if err := s.countNode(); err != nil {
								return nil, err
							}
							return &NullCoalescedNameNode{Name: nameStr}, nil
						}
						return nil, NewSyntaxError(
							fmt.Sprintf(`Variable "%s" is not valid.`, nameStr),
							tok.Cursor, s.stream.Expression(), nameStr, s.proposals,
						)
					}
					if alias, hasAlias := s.nameAliases[nameStr]; hasAlias {
						resolvedName = alias
					}
				}

				if err := s.countNode(); err != nil {
					return nil, err
				}
				node = &NameNode{Name: resolvedName}
			}
		}

	case TokenNumber, TokenString:
		if err := s.stream.Next(); err != nil {
			return nil, err
		}
		if err := s.countNode(); err != nil {
			return nil, err
		}
		return &ConstantNode{Value: tok.Value}, nil

	default:
		if tok.Test(TokenPunctuation, "[") {
			node, err = s.parseArrayExpression()
			if err != nil {
				return nil, err
			}
		} else if tok.Test(TokenPunctuation, "{") {
			node, err = s.parseHashExpression()
			if err != nil {
				return nil, err
			}
		} else {
			return nil, NewSyntaxError(
				fmt.Sprintf(`Unexpected token "%s" of value "%s".`, tok.Type, formatTokenValue(tok.Value)),
				tok.Cursor, s.stream.Expression(), "", nil,
			)
		}
	}

	return s.parsePostfixExpression(node)
}

func (s *parseState) parseArrayExpression() (*ArrayNode, error) {
	if err := s.stream.Expect(TokenPunctuation, "[", "An array element was expected"); err != nil {
		return nil, err
	}

	if err := s.countNode(); err != nil {
		return nil, err
	}
	node := &ArrayNode{}
	first := true
	for !s.stream.Current().Test(TokenPunctuation, "]") {
		if !first {
			if err := s.stream.Expect(TokenPunctuation, ",", "An array element must be followed by a comma"); err != nil {
				return nil, err
			}
			// Trailing comma allowed.
			if s.stream.Current().Test(TokenPunctuation, "]") {
				break
			}
		}
		first = false

		elem, err := s.parseExpression(0)
		if err != nil {
			return nil, err
		}
		if err := s.countNode(); err != nil {
			return nil, err
		}
		node.AddElement(elem, nil)
	}

	if err := s.stream.Expect(TokenPunctuation, "]", "An opened array is not properly closed"); err != nil {
		return nil, err
	}
	return node, nil
}

func (s *parseState) parseHashExpression() (*ArrayNode, error) {
	if err := s.stream.Expect(TokenPunctuation, "{", "A hash element was expected"); err != nil {
		return nil, err
	}

	if err := s.countNode(); err != nil {
		return nil, err
	}
	node := &ArrayNode{}
	first := true
	for !s.stream.Current().Test(TokenPunctuation, "}") {
		if !first {
			if err := s.stream.Expect(TokenPunctuation, ",", "A hash value must be followed by a comma"); err != nil {
				return nil, err
			}
			// Trailing comma allowed.
			if s.stream.Current().Test(TokenPunctuation, "}") {
				break
			}
		}
		first = false

		cur := s.stream.Current()
		var key Node
		switch {
		case cur.Type == TokenString || cur.Type == TokenName || cur.Type == TokenNumber:
			if err := s.countNode(); err != nil {
				return nil, err
			}
			key = &ConstantNode{Value: cur.Value}
			if err := s.stream.Next(); err != nil {
				return nil, err
			}
		case cur.Test(TokenPunctuation, "("):
			var err error
			key, err = s.parseExpression(0)
			if err != nil {
				return nil, err
			}
		default:
			return nil, NewSyntaxError(
				fmt.Sprintf(`A hash key must be a quoted string, a number, a name, or an expression enclosed in parentheses (unexpected token "%s" of value "%s".`,
					cur.Type, formatTokenValue(cur.Value)),
				cur.Cursor, s.stream.Expression(), "", nil,
			)
		}

		if err := s.stream.Expect(TokenPunctuation, ":", "A hash key must be followed by a colon (:)"); err != nil {
			return nil, err
		}
		val, err := s.parseExpression(0)
		if err != nil {
			return nil, err
		}
		node.AddElement(val, key)
	}

	if err := s.stream.Expect(TokenPunctuation, "}", "An opened hash is not properly closed"); err != nil {
		return nil, err
	}
	return node, nil
}

func (s *parseState) parsePostfixExpression(node Node) (Node, error) {
	tok := s.stream.Current()
	for tok.Type == TokenPunctuation {
		val, _ := tok.Value.(string)
		switch val {
		case ".", "?.":
			if err := s.enterNestingLevel(); err != nil {
				return nil, err
			}
			isNullSafe := val == "?."
			if err := s.stream.Next(); err != nil {
				return nil, err
			}
			tok = s.stream.Current()
			if tok.Test(TokenPunctuation, "[") {
				if !isNullSafe {
					return nil, NewSyntaxError("Expected name.", tok.Cursor, s.stream.Expression(), "", nil)
				}
				if err := s.stream.Next(); err != nil {
					return nil, err
				}
				arg, err := s.parseExpression(0)
				if err != nil {
					return nil, err
				}
				if err := s.stream.Expect(TokenPunctuation, "]", ""); err != nil {
					return nil, err
				}
				if err := s.countNode(); err != nil {
					return nil, err
				}
				node = &GetAttrNode{
					Target:     node,
					Attribute:  arg,
					Type:       ArrayCall,
					IsNullSafe: true,
				}
			} else {
				if err := s.stream.Next(); err != nil {
					return nil, err
				}
				tokStr, _ := tok.Value.(string)
				if tok.Type != TokenName && (tok.Type != TokenOperator || !isValidPropertyOperator(tokStr)) {
					return nil, NewSyntaxError("Expected name.", tok.Cursor, s.stream.Expression(), "", nil)
				}
				if err := s.countNode(); err != nil {
					return nil, err
				}
				attr := &ConstantNode{Value: tokStr, IsIdentifier: true, IsNullSafe: isNullSafe}
				var args *ArgumentsNode
				accessType := PropertyCall
				if s.stream.Current().Test(TokenPunctuation, "(") {
					accessType = MethodCall
					parsedArgs, err := s.parseArguments()
					if err != nil {
						return nil, err
					}
					args = parsedArgs
				}
				if err := s.countNode(); err != nil {
					return nil, err
				}
				node = &GetAttrNode{
					Target:    node,
					Attribute: attr,
					Arguments: args,
					Type:      accessType,
				}
			}

		case "[":
			if err := s.enterNestingLevel(); err != nil {
				return nil, err
			}
			if err := s.stream.Next(); err != nil {
				return nil, err
			}
			arg, err := s.parseExpression(0)
			if err != nil {
				return nil, err
			}
			if err := s.stream.Expect(TokenPunctuation, "]", ""); err != nil {
				return nil, err
			}
			if err := s.countNode(); err != nil {
				return nil, err
			}
			node = &GetAttrNode{
				Target:    node,
				Attribute: arg,
				Type:      ArrayCall,
			}

		default:
			return node, nil
		}

		tok = s.stream.Current()
	}
	return node, nil
}

func (s *parseState) parseArguments() (*ArgumentsNode, error) {
	if err := s.stream.Expect(TokenPunctuation, "(", "A list of arguments must begin with an opening parenthesis"); err != nil {
		return nil, err
	}
	var args []Node
	for !s.stream.Current().Test(TokenPunctuation, ")") {
		if len(args) > 0 {
			if err := s.stream.Expect(TokenPunctuation, ",", "Arguments must be separated by a comma"); err != nil {
				return nil, err
			}
		}
		arg, err := s.parseExpression(0)
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
	}
	if err := s.stream.Expect(TokenPunctuation, ")", "A list of arguments must be closed by a parenthesis"); err != nil {
		return nil, err
	}
	if err := s.countNode(); err != nil {
		return nil, err
	}
	return &ArgumentsNode{Args: args}, nil
}

// checkDepth iteratively validates that the final AST does not exceed
// maxNestingDepth, catching chains of binary operators or property accesses
// inside nested parentheses (matching Symfony's Parser::checkDepth).
func (s *parseState) checkDepth(root Node) error {
	type frame struct {
		node  Node
		depth int
	}
	stack := []frame{{node: root, depth: 1}}
	seen := make(map[Node]int)

	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if f.depth > s.parser.maxNestingDepth {
			return newSyntaxErrorWithCause(
				fmt.Sprintf("Expression is nested too deeply, the maximum nesting level is %d", s.parser.maxNestingDepth),
				s.stream.Current().Cursor, s.stream.Expression(), "", nil, ErrLimitExceeded,
			)
		}

		if prev, ok := seen[f.node]; ok && prev >= f.depth {
			continue
		}
		seen[f.node] = f.depth

		children := f.node.children()
		for _, child := range slices.Backward(children) {
			if child != nil {
				stack = append(stack, frame{node: child, depth: f.depth + 1})
			}
		}
	}
	return nil
}
