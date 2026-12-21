package workflow

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"strconv"
	"strings"
	"zhiheng/internal/core"
)

func validJSON(v string) bool {
	v = strings.TrimSpace(v)
	return len(v) > 1 && (v[0] == '{' || v[0] == '[') && json.Valid([]byte(v))
}

var expressionError = core.Bad("条件表达式须为布尔值，仅支持已声明的变量、比较、加减、逻辑和括号")

func variable(x ast.Expr) (string, bool) {
	switch v := x.(type) {
	case *ast.Ident:
		return v.Name, true
	case *ast.SelectorExpr:
		if left, ok := variable(v.X); ok {
			return left + "." + v.Sel.Name, true
		}
	}
	return "", false
}
func (c Context) Condition(n Node) (bool, error) {
	if !core.Text(n.Expression, 400) {
		return false, expressionError
	}
	tree, e := parser.ParseExpr(n.Expression)
	if e != nil {
		return false, expressionError
	}
	count := 0
	var visit func(ast.Expr) (any, error)
	visit = func(x ast.Expr) (any, error) {
		count++
		if count > 64 {
			return nil, expressionError
		}
		switch v := x.(type) {
		case *ast.ParenExpr:
			return visit(v.X)
		case *ast.Ident, *ast.SelectorExpr:
			k, ok := variable(x)
			if !ok {
				return nil, expressionError
			}
			if k == "true" || k == "false" {
				return k == "true", nil
			}
			return c.lookup(n, k)
		case *ast.BasicLit:
			if v.Kind == token.STRING {
				return strconv.Unquote(v.Value)
			}
			if v.Kind == token.INT || v.Kind == token.FLOAT {
				f, e := strconv.ParseFloat(v.Value, 64)
				if e == nil && !math.IsInf(f, 0) {
					return f, nil
				}
			}
		case *ast.UnaryExpr:
			one, e := visit(v.X)
			if e != nil {
				return nil, e
			}
			if b, ok := one.(bool); ok && v.Op == token.NOT {
				return !b, nil
			}
			if f, ok := one.(float64); ok && v.Op == token.SUB {
				return -f, nil
			}
		case *ast.BinaryExpr:
			a, e := visit(v.X)
			if e != nil {
				return nil, e
			}
			b, e := visit(v.Y)
			if e != nil {
				return nil, e
			}
			switch left := a.(type) {
			case bool:
				right, ok := b.(bool)
				if !ok {
					return nil, expressionError
				}
				switch v.Op {
				case token.LAND:
					return left && right, nil
				case token.LOR:
					return left || right, nil
				case token.EQL:
					return left == right, nil
				case token.NEQ:
					return left != right, nil
				}
			case float64:
				right, ok := b.(float64)
				if !ok {
					return nil, expressionError
				}
				switch v.Op {
				case token.ADD:
					return left + right, nil
				case token.SUB:
					return left - right, nil
				case token.LSS:
					return left < right, nil
				case token.LEQ:
					return left <= right, nil
				case token.GTR:
					return left > right, nil
				case token.GEQ:
					return left >= right, nil
				case token.EQL:
					return left == right, nil
				case token.NEQ:
					return left != right, nil
				}
			case string:
				right, ok := b.(string)
				if !ok {
					return nil, expressionError
				}
				switch v.Op {
				case token.EQL:
					return left == right, nil
				case token.NEQ:
					return left != right, nil
				case token.LSS:
					return left < right, nil
				case token.LEQ:
					return left <= right, nil
				case token.GTR:
					return left > right, nil
				case token.GEQ:
					return left >= right, nil
				}
			}
		}
		return nil, expressionError
	}
	result, e := visit(tree)
	if e != nil {
		return false, e
	}
	ok, valid := result.(bool)
	if !valid {
		return false, expressionError
	}
	return ok, nil
}
