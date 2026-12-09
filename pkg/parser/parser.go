package parser

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

type rawStmt struct {
	id     string
	idType TokenType
	tokens []Token
}

func splitStatements(tokens []Token) []rawStmt {
	var stmts []rawStmt
	pos := 0
	n := len(tokens)

	for pos < n {
		for pos < n && tokens[pos].T == TokNewline {
			pos++
		}
		if pos >= n || tokens[pos].T == TokEOF {
			break
		}

		tok := tokens[pos]
		if tok.T != TokIdent && tok.T != TokType && tok.T != TokStateVar {
			for pos < n && tokens[pos].T != TokNewline && tokens[pos].T != TokEOF {
				pos++
			}
			continue
		}
		id := tok.Str
		idType := tok.T
		pos++

		if pos >= n || tokens[pos].T != TokEquals {
			for pos < n && tokens[pos].T != TokNewline && tokens[pos].T != TokEOF {
				pos++
			}
			continue
		}
		pos++

		var expr []Token
		depth := 0
		ternaryDepth := 0
		for pos < n && tokens[pos].T != TokEOF {
			tt := tokens[pos].T
			if tt == TokNewline && depth <= 0 && ternaryDepth <= 0 {
				peek := pos + 1
				for peek < n && tokens[peek].T == TokNewline {
					peek++
				}
				nextT := TokEOF
				if peek < n {
					nextT = tokens[peek].T
				}
				if nextT == TokQuestion || (nextT == TokColon && ternaryDepth > 0) {
					pos++
					continue
				}
				break
			}
			if tt == TokNewline {
				pos++
				continue
			}
			switch tt {
			case TokLParen, TokLBrack, TokLBrace:
				depth++
			case TokRParen, TokRBrack, TokRBrace:
				if depth > 0 {
					depth--
				}
			case TokQuestion:
				if depth == 0 {
					ternaryDepth++
				}
			case TokColon:
				if depth == 0 && ternaryDepth > 0 {
					ternaryDepth--
				}
			}
			expr = append(expr, tokens[pos])
			pos++
		}
		if len(expr) > 0 {
			stmts = append(stmts, rawStmt{id: id, idType: idType, tokens: expr})
		}
	}
	return stmts
}

type exprNode struct {
	kind   string // literal, ref, array, object, member, index, unary, binary, ternary, call
	val    any
	isNull bool
	name   string
	isFunc bool
	args   []*exprNode
	items  []*exprNode
	obj    []objEntry
	target *exprNode
	field  string
	idx    *exprNode
	op     string
	left   *exprNode
	right  *exprNode
	cond   *exprNode
	tTrue  *exprNode
	tFalse *exprNode
}

type objEntry struct {
	key string
	val *exprNode
}

type exprParser struct {
	tokens []Token
	pos    int
}

func (p *exprParser) peek() Token {
	if p.pos >= len(p.tokens) {
		return Token{T: TokEOF}
	}
	return p.tokens[p.pos]
}

func (p *exprParser) advance() Token {
	t := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return t
}

func (p *exprParser) parseTernary() *exprNode {
	cond := p.parseOr()
	if p.peek().T == TokQuestion {
		p.advance()
		wt := p.parseTernary()
		if p.peek().T == TokColon {
			p.advance()
		}
		wf := p.parseTernary()
		return &exprNode{kind: "ternary", cond: cond, tTrue: wt, tFalse: wf}
	}
	return cond
}

func (p *exprParser) parseOr() *exprNode {
	left := p.parseAnd()
	for p.peek().T == TokOr {
		p.advance()
		left = &exprNode{kind: "binary", op: "||", left: left, right: p.parseAnd()}
	}
	return left
}

func (p *exprParser) parseAnd() *exprNode {
	left := p.parseEquality()
	for p.peek().T == TokAnd {
		p.advance()
		left = &exprNode{kind: "binary", op: "&&", left: left, right: p.parseEquality()}
	}
	return left
}

func (p *exprParser) parseEquality() *exprNode {
	left := p.parseComparison()
	for p.peek().T == TokEq || p.peek().T == TokNeq {
		op := p.advance().Str
		left = &exprNode{kind: "binary", op: op, left: left, right: p.parseComparison()}
	}
	return left
}

func (p *exprParser) parseComparison() *exprNode {
	left := p.parseAdditive()
	for p.peek().T == TokGt || p.peek().T == TokLt || p.peek().T == TokGte || p.peek().T == TokLte {
		op := p.advance().Str
		left = &exprNode{kind: "binary", op: op, left: left, right: p.parseAdditive()}
	}
	return left
}

func (p *exprParser) parseAdditive() *exprNode {
	left := p.parseMultiplicative()
	for p.peek().T == TokPlus || p.peek().T == TokMinus {
		op := p.advance().Str
		left = &exprNode{kind: "binary", op: op, left: left, right: p.parseMultiplicative()}
	}
	return left
}

func (p *exprParser) parseMultiplicative() *exprNode {
	left := p.parseUnary()
	for p.peek().T == TokStar || p.peek().T == TokSlash || p.peek().T == TokPercent {
		op := p.advance().Str
		left = &exprNode{kind: "binary", op: op, left: left, right: p.parseUnary()}
	}
	return left
}

func (p *exprParser) parseUnary() *exprNode {
	if p.peek().T == TokBang || p.peek().T == TokMinus {
		op := p.advance().Str
		return &exprNode{kind: "unary", op: op, target: p.parseUnary()}
	}
	return p.parsePostfix()
}

func (p *exprParser) parsePostfix() *exprNode {
	expr := p.parsePrimary()
	for {
		tok := p.peek()
		if tok.T == TokDot {
			p.advance()
			ft := p.peek()
			if ft.T != TokEOF {
				p.advance()
				field := ft.Str
				if ft.T == TokStateVar && len(field) > 1 {
					field = field[1:]
				}
				expr = &exprNode{kind: "member", target: expr, field: field}
			}
		} else if tok.T == TokLBrack {
			p.advance()
			idx := p.parseTernary()
			if p.peek().T == TokRBrack {
				p.advance()
			}
			expr = &exprNode{kind: "index", target: expr, idx: idx}
		} else {
			break
		}
	}
	return expr
}

func (p *exprParser) parsePrimary() *exprNode {
	tok := p.peek()
	switch tok.T {
	case TokString:
		p.advance()
		return &exprNode{kind: "literal", val: tok.Str}
	case TokNumber:
		p.advance()
		return &exprNode{kind: "literal", val: tok.Num}
	case TokBool:
		p.advance()
		return &exprNode{kind: "literal", val: tok.Bool}
	case TokNull:
		p.advance()
		return &exprNode{kind: "literal", val: nil, isNull: true}
	case TokLParen:
		p.advance()
		inner := p.parseTernary()
		if p.peek().T == TokRParen {
			p.advance()
		}
		return inner
	case TokLBrack:
		p.advance()
		var items []*exprNode
		for p.peek().T != TokRBrack && p.peek().T != TokEOF {
			if p.peek().T == TokComma {
				p.advance()
				continue
			}
			items = append(items, p.parseTernary())
			if p.peek().T == TokComma {
				p.advance()
			}
		}
		if p.peek().T == TokRBrack {
			p.advance()
		}
		return &exprNode{kind: "array", items: items}
	case TokLBrace:
		p.advance()
		var entries []objEntry
		for p.peek().T != TokRBrace && p.peek().T != TokEOF {
			if p.peek().T == TokComma {
				p.advance()
				continue
			}
			kt := p.advance()
			key := "?"
			if kt.T == TokStateVar && len(kt.Str) > 1 {
				key = kt.Str[1:]
			} else if kt.Str != "" {
				key = kt.Str
			}
			if p.peek().T == TokColon {
				p.advance()
			}
			val := p.parseTernary()
			entries = append(entries, objEntry{key: key, val: val})
			if p.peek().T == TokComma {
				p.advance()
			}
		}
		if p.peek().T == TokRBrace {
			p.advance()
		}
		return &exprNode{kind: "object", obj: entries}
	case TokType, TokFuncName:
		if p.pos+1 < len(p.tokens) && p.tokens[p.pos+1].T == TokLParen {
			isFunc := tok.T == TokFuncName
			name := tok.Str
			p.advance()
			p.advance()
			var args []*exprNode
			for p.peek().T != TokRParen && p.peek().T != TokEOF {
				if p.peek().T == TokComma {
					p.advance()
					continue
				}
				args = append(args, p.parseTernary())
				if p.peek().T == TokComma {
					p.advance()
				}
			}
			if p.peek().T == TokRParen {
				p.advance()
			}
			return &exprNode{kind: "call", name: name, isFunc: isFunc, args: args}
		}
		p.advance()
		return &exprNode{kind: "ref", name: tok.Str}
	case TokIdent, TokStateVar:
		p.advance()
		return &exprNode{kind: "ref", name: tok.Str}
	default:
		p.advance()
		return &exprNode{kind: "literal", val: nil}
	}
}

func toNumber(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0
		}
		return n
	}
	return 0
}

func isTruthy(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case int:
		return x != 0
	case string:
		return x != ""
	}
	return true
}

func looseEq(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	switch xa := a.(type) {
	case float64:
		switch xb := b.(type) {
		case float64:
			return xa == xb
		case string:
			n, err := strconv.ParseFloat(strings.TrimSpace(xb), 64)
			return err == nil && xa == n
		case bool:
			return looseEq(xa, toNumber(xb))
		}
	case string:
		switch xb := b.(type) {
		case string:
			return xa == xb
		case float64:
			return looseEq(xb, xa)
		}
	case bool:
		if xb, ok := b.(bool); ok {
			return xa == xb
		}
		return looseEq(toNumber(xa), b)
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}

func toStr(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == math.Trunc(x) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	return fmt.Sprint(v)
}

func evalFieldPath(obj any, path string) any {
	if path == "" {
		return obj
	}
	cur := obj
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	return cur
}

func deepCopyVal(v any) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = deepCopyVal(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = deepCopyVal(val)
		}
		return out
	}
	return v
}

type evaluator struct {
	stmtAST      map[string]*exprNode
	state        map[string]any
	queryResults map[string]any
	cache        map[string]any
	visiting     map[string]bool
	unresolved   map[string]bool
}

func (e *evaluator) evalActionStep(node *exprNode, env map[string]any) *Action {
	if node == nil {
		return nil
	}
	if node.kind == "call" && !node.isFunc && node.name == "Action" {
		var listVal any
		if len(node.args) > 0 {
			listVal = e.evalExpr(node.args[0], env)
		}
		var steps []ActionStep
		if arr, ok := listVal.([]any); ok {
			for _, item := range arr {
				if act, ok := item.(*Action); ok && act != nil {
					steps = append(steps, act.Steps...)
				}
			}
		}
		return &Action{Steps: steps}
	}
	if node.kind == "call" && node.isFunc {
		varName := func(idx int) string {
			if idx < len(node.args) && node.args[idx] != nil {
				if node.args[idx].name != "" {
					return node.args[idx].name
				}
				if s, ok := e.evalExpr(node.args[idx], env).(string); ok {
					return s
				}
			}
			return ""
		}
		switch node.name {
		case "Set", "SetState":
			target := varName(0)
			var val any
			if len(node.args) > 1 {
				val = e.evalExpr(node.args[1], env)
			}
			return &Action{Steps: []ActionStep{{Type: "Set", Var: target, Value: val}}}
		case "Toggle", "ToggleState":
			return &Action{Steps: []ActionStep{{Type: "ToggleState", Var: varName(0)}}}
		case "Increment":
			var delta any = float64(1)
			if len(node.args) > 1 {
				delta = e.evalExpr(node.args[1], env)
			}
			return &Action{Steps: []ActionStep{{Type: "Increment", Var: varName(0), Value: delta}}}
		case "AppendItem":
			var item any
			if len(node.args) > 1 {
				item = e.evalExpr(node.args[1], env)
			}
			return &Action{Steps: []ActionStep{{Type: "AppendItem", Var: varName(0), Value: item}}}
		case "RemoveItem":
			var item any
			if len(node.args) > 1 {
				item = e.evalExpr(node.args[1], env)
			}
			return &Action{Steps: []ActionStep{{Type: "RemoveItem", Var: varName(0), Value: item}}}
		case "Reset":
			var vars []string
			for _, a := range node.args {
				if a.name != "" {
					vars = append(vars, a.name)
				}
			}
			return &Action{Steps: []ActionStep{{Type: "Reset", Vars: vars}}}
		case "Run":
			target := ""
			if len(node.args) > 0 {
				target = node.args[0].name
			}
			return &Action{Steps: []ActionStep{{Type: "Run", Target: target}}}
		case "ToAssistant", "Prompt", "Submit", "SendAction":
			msg := ""
			var ctx any
			if len(node.args) > 0 {
				msg = toStr(e.evalExpr(node.args[0], env))
			}
			if len(node.args) > 1 {
				ctx = e.evalExpr(node.args[1], env)
			}
			return &Action{Steps: []ActionStep{{Type: "ToAssistant", Message: msg, Context: ctx}}}
		case "OpenModal", "Inspect":
			var args []any
			for _, a := range node.args {
				args = append(args, e.evalExpr(a, env))
			}
			title := ""
			var ctx any
			if len(args) == 1 {
				if s, ok := args[0].(string); ok {
					title = s
				} else {
					ctx = args[0]
				}
			} else if len(args) >= 2 {
				title = toStr(args[0])
				ctx = args[1]
			}
			return &Action{Steps: []ActionStep{{Type: node.name, Message: title, Context: ctx, Args: args}}}
		case "CloseModal":
			return &Action{Steps: []ActionStep{{Type: "CloseModal"}}}
		case "CopyToClipboard":
			var args []any
			for _, a := range node.args {
				args = append(args, e.evalExpr(a, env))
			}
			txt := ""
			if len(args) > 0 {
				txt = toStr(args[0])
			}
			return &Action{Steps: []ActionStep{{Type: "CopyToClipboard", Message: txt, Args: args}}}
		case "OpenUrl":
			u := ""
			if len(node.args) > 0 {
				u = toStr(e.evalExpr(node.args[0], env))
			}
			return &Action{Steps: []ActionStep{{Type: "OpenUrl", URL: u}}}
		default:
			var args []any
			for _, a := range node.args {
				args = append(args, e.evalExpr(a, env))
			}
			return &Action{Steps: []ActionStep{{Type: "Custom", Name: node.name, Args: args}}}
		}
	}
	return nil
}

func (e *evaluator) evalRef(name string) any {
	if strings.HasPrefix(name, "$") {
		if _, exists := e.state[name]; !exists {
			if ast, ok := e.stmtAST[name]; ok && !e.visiting[name] {
				e.visiting[name] = true
				e.state[name] = e.evalExpr(ast, nil)
				delete(e.visiting, name)
			}
		}
		return e.state[name]
	}
	if v, ok := e.queryResults[name]; ok {
		return v
	}
	if v, ok := e.cache[name]; ok {
		return v
	}
	ast, ok := e.stmtAST[name]
	if !ok {
		e.unresolved[name] = true
		return nil
	}
	if e.visiting[name] {
		return nil
	}
	e.visiting[name] = true
	val := e.evalExpr(ast, nil)
	delete(e.visiting, name)
	e.cache[name] = val
	return val
}

func (e *evaluator) evalBuiltin(name string, args []*exprNode, env map[string]any) any {
	arg := func(i int) any {
		if i >= len(args) {
			return nil
		}
		return e.evalExpr(args[i], env)
	}
	switch name {
	case "Count":
		if arr, ok := arg(0).([]any); ok {
			return float64(len(arr))
		}
		return float64(0)
	case "First":
		if arr, ok := arg(0).([]any); ok && len(arr) > 0 {
			return arr[0]
		}
		return nil
	case "Last":
		if arr, ok := arg(0).([]any); ok && len(arr) > 0 {
			return arr[len(arr)-1]
		}
		return nil
	case "Sum":
		arr, ok := arg(0).([]any)
		if !ok {
			return float64(0)
		}
		sum := 0.0
		for _, v := range arr {
			sum += toNumber(v)
		}
		return sum
	case "Avg":
		arr, ok := arg(0).([]any)
		if !ok || len(arr) == 0 {
			return float64(0)
		}
		sum := 0.0
		for _, v := range arr {
			sum += toNumber(v)
		}
		return sum / float64(len(arr))
	case "Min":
		arr, ok := arg(0).([]any)
		if !ok || len(arr) == 0 {
			return float64(0)
		}
		m := toNumber(arr[0])
		for _, v := range arr[1:] {
			if n := toNumber(v); n < m {
				m = n
			}
		}
		return m
	case "Max":
		arr, ok := arg(0).([]any)
		if !ok || len(arr) == 0 {
			return float64(0)
		}
		m := toNumber(arr[0])
		for _, v := range arr[1:] {
			if n := toNumber(v); n > m {
				m = n
			}
		}
		return m
	case "Filter":
		arr, ok := arg(0).([]any)
		if !ok {
			return []any{}
		}
		field := toStr(arg(1))
		op := toStr(arg(2))
		if op == "" {
			op = "=="
		}
		target := arg(3)
		out := make([]any, 0)
		for _, item := range arr {
			val := evalFieldPath(item, field)
			match := false
			switch op {
			case "==":
				match = looseEq(val, target)
			case "!=":
				match = !looseEq(val, target)
			case ">":
				match = toNumber(val) > toNumber(target)
			case "<":
				match = toNumber(val) < toNumber(target)
			case ">=":
				match = toNumber(val) >= toNumber(target)
			case "<=":
				match = toNumber(val) <= toNumber(target)
			case "contains":
				ts := toStr(target)
				if ts == "" {
					match = true
				} else if sliceVal, ok := val.([]any); ok {
					for _, elem := range sliceVal {
						if strings.Contains(toStr(elem), ts) {
							match = true
							break
						}
					}
				} else {
					match = strings.Contains(toStr(val), ts)
				}
			}
			if match {
				out = append(out, item)
			}
		}
		return out
	case "Sort":
		arr, ok := arg(0).([]any)
		if !ok {
			return arg(0)
		}
		field := toStr(arg(1))
		dir := toStr(arg(2))
		copied := make([]any, len(arr))
		copy(copied, arr)
		sort.SliceStable(copied, func(i, j int) bool {
			va := evalFieldPath(copied[i], field)
			vb := evalFieldPath(copied[j], field)
			na, errA := strconv.ParseFloat(toStr(va), 64)
			nb, errB := strconv.ParseFloat(toStr(vb), 64)
			var less bool
			if errA == nil && errB == nil {
				less = na < nb
			} else {
				less = toStr(va) < toStr(vb)
			}
			if dir == "desc" {
				return !less && !looseEq(va, vb)
			}
			return less
		})
		return copied
	case "Round":
		v := arg(0)
		dec := int(toNumber(arg(1)))
		factor := math.Pow10(dec)
		roundOne := func(x any) float64 {
			return math.Round(toNumber(x)*factor) / factor
		}
		if arr, ok := v.([]any); ok {
			out := make([]any, len(arr))
			for i, item := range arr {
				out[i] = roundOne(item)
			}
			return out
		}
		return roundOne(v)
	case "Abs":
		return math.Abs(toNumber(arg(0)))
	case "Floor":
		return math.Floor(toNumber(arg(0)))
	case "Ceil":
		return math.Ceil(toNumber(arg(0)))
	case "Upper":
		return strings.ToUpper(toStr(arg(0)))
	case "Lower":
		return strings.ToLower(toStr(arg(0)))
	case "Join":
		if arr, ok := arg(0).([]any); ok {
			sep := toStr(arg(1))
			if sep == "" && len(args) < 2 {
				sep = ", "
			}
			parts := make([]string, len(arr))
			for i, item := range arr {
				parts[i] = toStr(item)
			}
			return strings.Join(parts, sep)
		}
		return toStr(arg(0))
	case "Each":
		arr, ok := arg(0).([]any)
		varName := toStr(arg(1))
		if !ok || varName == "" || len(args) < 3 {
			return []any{}
		}
		tpl := args[2]
		out := make([]any, 0, len(arr))
		for _, item := range arr {
			childEnv := make(map[string]any, len(env)+1)
			for k, v := range env {
				childEnv[k] = v
			}
			childEnv[varName] = item
			if rendered := e.evalExpr(tpl, childEnv); rendered != nil {
				out = append(out, rendered)
			}
		}
		return out
	}
	return nil
}

func (e *evaluator) evalExpr(node *exprNode, env map[string]any) any {
	if node == nil {
		return nil
	}
	switch node.kind {
	case "literal":
		return node.val
	case "ref":
		if env != nil {
			if v, ok := env[node.name]; ok {
				return v
			}
		}
		return e.evalRef(node.name)
	case "array":
		out := make([]any, 0, len(node.items))
		for _, item := range node.items {
			v := e.evalExpr(item, env)
			if v != nil || item.isNull {
				out = append(out, v)
			}
		}
		return out
	case "object":
		out := make(map[string]any, len(node.obj))
		for _, entry := range node.obj {
			out[entry.key] = e.evalExpr(entry.val, env)
		}
		return out
	case "member":
		obj := e.evalExpr(node.target, env)
		if arr, ok := obj.([]any); ok {
			if node.field == "length" {
				return float64(len(arr))
			}
			plucked := make([]any, 0, len(arr))
			for _, item := range arr {
				if m, ok := item.(map[string]any); ok {
					plucked = append(plucked, m[node.field])
				}
			}
			return plucked
		}
		if m, ok := obj.(map[string]any); ok {
			return m[node.field]
		}
		return nil
	case "index":
		obj := e.evalExpr(node.target, env)
		idx := e.evalExpr(node.idx, env)
		if arr, ok := obj.([]any); ok {
			i := int(toNumber(idx))
			if i >= 0 && i < len(arr) {
				return arr[i]
			}
			return nil
		}
		if m, ok := obj.(map[string]any); ok {
			return m[toStr(idx)]
		}
		return nil
	case "unary":
		v := e.evalExpr(node.target, env)
		if node.op == "!" {
			return !isTruthy(v)
		}
		if node.op == "-" {
			return -toNumber(v)
		}
		return v
	case "binary":
		if node.op == "&&" {
			l := e.evalExpr(node.left, env)
			if isTruthy(l) {
				return e.evalExpr(node.right, env)
			}
			return l
		}
		if node.op == "||" {
			l := e.evalExpr(node.left, env)
			if isTruthy(l) {
				return l
			}
			return e.evalExpr(node.right, env)
		}
		l := e.evalExpr(node.left, env)
		r := e.evalExpr(node.right, env)
		switch node.op {
		case "+":
			_, ls := l.(string)
			_, rs := r.(string)
			if ls || rs {
				return toStr(l) + toStr(r)
			}
			return toNumber(l) + toNumber(r)
		case "-":
			return toNumber(l) - toNumber(r)
		case "*":
			return toNumber(l) * toNumber(r)
		case "/":
			d := toNumber(r)
			if d == 0 {
				return float64(0)
			}
			return toNumber(l) / d
		case "%":
			d := toNumber(r)
			if d == 0 {
				return float64(0)
			}
			return math.Mod(toNumber(l), d)
		case "==":
			return looseEq(l, r)
		case "!=":
			return !looseEq(l, r)
		case ">":
			return toNumber(l) > toNumber(r)
		case "<":
			return toNumber(l) < toNumber(r)
		case ">=":
			return toNumber(l) >= toNumber(r)
		case "<=":
			return toNumber(l) <= toNumber(r)
		}
	case "ternary":
		if isTruthy(e.evalExpr(node.cond, env)) {
			return e.evalExpr(node.tTrue, env)
		}
		return e.evalExpr(node.tFalse, env)
	case "call":
		if node.isFunc {
			switch node.name {
			case "ToAssistant", "Prompt", "Submit", "SendAction",
				"OpenUrl", "Set", "SetState", "Reset", "Run",
				"Toggle", "ToggleState", "Increment", "AppendItem", "RemoveItem",
				"OpenModal", "Inspect", "CloseModal", "CopyToClipboard":
				return e.evalActionStep(node, env)
			default:
				return e.evalBuiltin(node.name, node.args, env)
			}
		}
		switch node.name {
		case "Action":
			return e.evalActionStep(node, env)
		case "Query":
			if len(node.args) >= 3 {
				return e.evalExpr(node.args[2], env)
			}
			return map[string]any{}
		case "Mutation":
			return map[string]any{"status": "idle", "data": nil, "error": nil}
		}
		args := make([]any, len(node.args))
		bindings := make(map[int]string)
		for i, a := range node.args {
			if a.kind == "ref" && strings.HasPrefix(a.name, "$") {
				bindings[i] = a.name
			}
			args[i] = e.evalExpr(a, env)
		}
		return &Node{Type: node.name, Args: args, Bindings: bindings}
	}
	return nil
}

// Parse parses an OpenUI Lang program (possibly partial/streaming) and preserves existingState.
func Parse(raw string, existingState map[string]any) ParseResult {
	return ParseWithQueries(raw, existingState, nil)
}

// ParseWithQueries parses an OpenUI Lang program and resolves Query/Mutation statements against queryResults.
func ParseWithQueries(raw string, existingState, queryResults map[string]any) ParseResult {
	stripped := StripProtocolMarkers(raw)
	extracted := ExtractFences(stripped)
	noComments := StripComments(extracted)
	closed, incomplete := AutoClose(noComments)

	tokens := Tokenize(closed)
	rawStmts := splitStatements(tokens)

	var order []string
	stmtAST := make(map[string]*exprNode)
	isState := make(map[string]bool)
	for _, st := range rawStmts {
		if _, exists := stmtAST[st.id]; !exists {
			order = append(order, st.id)
		}
		p := &exprParser{tokens: st.tokens}
		stmtAST[st.id] = p.parseTernary()
		if st.idType == TokStateVar {
			isState[st.id] = true
		}
	}

	state := make(map[string]any, len(existingState))
	for k, v := range existingState {
		state[k] = deepCopyVal(v)
	}

	ev := &evaluator{
		stmtAST:      stmtAST,
		state:        state,
		queryResults: queryResults,
		cache:        make(map[string]any),
		visiting:     make(map[string]bool),
		unresolved:   make(map[string]bool),
	}

	stateDefaults := make(map[string]any)
	for _, id := range order {
		if isState[id] {
			def := ev.evalExpr(stmtAST[id], nil)
			stateDefaults[id] = def
			if _, exists := state[id]; !exists {
				state[id] = deepCopyVal(def)
			}
		}
	}

	var queries []QuerySpec
	var mutations []MutationSpec
	for _, id := range order {
		ast := stmtAST[id]
		if ast != nil && ast.kind == "call" && !ast.isFunc {
			switch ast.name {
			case "Query":
				tool := ""
				if len(ast.args) > 0 {
					tool = toStr(ev.evalExpr(ast.args[0], nil))
				}
				var argsMap map[string]any
				var deps []string
				if len(ast.args) > 1 {
					if m, ok := ev.evalExpr(ast.args[1], nil).(map[string]any); ok {
						argsMap = m
					}
					deps = collectStateDeps(ast.args[1])
				}
				var defs any
				if len(ast.args) > 2 {
					defs = ev.evalExpr(ast.args[2], nil)
				}
				var refresh float64
				if len(ast.args) > 3 {
					refresh = toNumber(ev.evalExpr(ast.args[3], nil))
				}
				queries = append(queries, QuerySpec{
					ID:             id,
					Tool:           tool,
					Args:           argsMap,
					Defaults:       defs,
					RefreshSeconds: refresh,
					StateDeps:      deps,
					ArgsSignature:  fmt.Sprintf("%s|%v", tool, argsMap),
				})
			case "Mutation":
				tool := ""
				if len(ast.args) > 0 {
					tool = toStr(ev.evalExpr(ast.args[0], nil))
				}
				var argsMap map[string]any
				if len(ast.args) > 1 {
					if m, ok := ev.evalExpr(ast.args[1], nil).(map[string]any); ok {
						argsMap = m
					}
				}
				mutations = append(mutations, MutationSpec{
					ID:   id,
					Tool: tool,
					Args: argsMap,
				})
			}
		}
	}

	var root *Node
	if _, ok := stmtAST["root"]; ok {
		if n, ok := ev.evalRef("root").(*Node); ok {
			root = n
		}
	} else {
		for _, id := range order {
			if !isState[id] {
				ast := stmtAST[id]
				if ast.kind == "call" && !ast.isFunc && (ast.name == "Card" || ast.name == "Stack" || ast.name == "Grid") {
					if n, ok := ev.evalRef(id).(*Node); ok {
						root = n
						break
					}
				}
			}
		}
	}

	unresolved := make([]string, 0, len(ev.unresolved))
	for k := range ev.unresolved {
		unresolved = append(unresolved, k)
	}
	sort.Strings(unresolved)

	return ParseResult{
		Root:          root,
		State:         state,
		StateDefaults: stateDefaults,
		Queries:       queries,
		Mutations:     mutations,
		Unresolved:    unresolved,
		Incomplete:    incomplete,
	}
}

func collectStateDeps(node *exprNode) []string {
	seen := make(map[string]bool)
	var walk func(n *exprNode)
	walk = func(n *exprNode) {
		if n == nil {
			return
		}
		if n.kind == "ref" && strings.HasPrefix(n.name, "$") {
			seen[n.name] = true
		}
		walk(n.target)
		walk(n.idx)
		walk(n.left)
		walk(n.right)
		walk(n.cond)
		walk(n.tTrue)
		walk(n.tFalse)
		for _, a := range n.args {
			walk(a)
		}
		for _, it := range n.items {
			walk(it)
		}
		for _, e := range n.obj {
			walk(e.val)
		}
	}
	walk(node)
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// StreamParser accumulates streamed OpenUI Lang chunks and maintains reactive state.
type StreamParser struct {
	buffer       string
	State        map[string]any
	QueryResults map[string]any
	prevDefaults map[string]any
	LastResult   ParseResult
}

func NewStreamParser() *StreamParser {
	return &StreamParser{
		State:        make(map[string]any),
		QueryResults: make(map[string]any),
		prevDefaults: make(map[string]any),
	}
}

func (s *StreamParser) Push(chunk string) ParseResult {
	s.buffer += chunk
	// Allow truncated $var defaults from earlier chunks to update until user mutates them.
	for k, prevDef := range s.prevDefaults {
		if cur, exists := s.State[k]; exists && reflect.DeepEqual(cur, prevDef) {
			delete(s.State, k)
		}
	}
	s.LastResult = ParseWithQueries(s.buffer, s.State, s.QueryResults)
	s.State = s.LastResult.State
	s.prevDefaults = make(map[string]any, len(s.LastResult.StateDefaults))
	for k, v := range s.LastResult.StateDefaults {
		s.prevDefaults[k] = deepCopyVal(v)
	}
	return s.LastResult
}

func (s *StreamParser) Reparse() ParseResult {
	s.LastResult = ParseWithQueries(s.buffer, s.State, s.QueryResults)
	s.State = s.LastResult.State
	return s.LastResult
}

func (s *StreamParser) Finish() ParseResult {
	return s.Reparse()
}

func (s *StreamParser) ResetVar(name string) {
	if def, ok := s.LastResult.StateDefaults[name]; ok {
		s.State[name] = deepCopyVal(def)
	} else {
		delete(s.State, name)
	}
}

func (s *StreamParser) Buffer() string {
	return s.buffer
}
