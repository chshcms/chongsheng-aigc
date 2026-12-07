package agent

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// 受限表达式沙箱：只支持数字、字符串、布尔、比较、四则运算与少量纯函数，
// 不允许网络、文件系统、循环与任意代码执行，用于 code 节点与 calc 工具。

type exprToken struct {
	kind string // num / str / ident / op
	text string
}

type exprParser struct {
	tokens []exprToken
	pos    int
	vars   map[string]string
}

func tokenizeExpr(src string) ([]exprToken, error) {
	tokens := []exprToken{}
	runes := []rune(src)
	for i := 0; i < len(runes); {
		ch := runes[i]
		switch {
		case unicode.IsSpace(ch):
			i++
		case ch == '"' || ch == '\'':
			quote := ch
			i++
			var b strings.Builder
			for i < len(runes) && runes[i] != quote {
				if runes[i] == '\\' && i+1 < len(runes) {
					i++
				}
				b.WriteRune(runes[i])
				i++
			}
			if i >= len(runes) {
				return nil, fmt.Errorf("字符串未闭合")
			}
			i++
			tokens = append(tokens, exprToken{kind: "str", text: b.String()})
		case unicode.IsDigit(ch) || (ch == '.' && i+1 < len(runes) && unicode.IsDigit(runes[i+1])):
			start := i
			for i < len(runes) && (unicode.IsDigit(runes[i]) || runes[i] == '.') {
				i++
			}
			tokens = append(tokens, exprToken{kind: "num", text: string(runes[start:i])})
		case unicode.IsLetter(ch) || ch == '_':
			start := i
			for i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_' || runes[i] == '.') {
				i++
			}
			tokens = append(tokens, exprToken{kind: "ident", text: string(runes[start:i])})
		default:
			two := ""
			if i+1 < len(runes) {
				two = string(runes[i : i+2])
			}
			switch two {
			case "==", "!=", ">=", "<=", "&&", "||":
				tokens = append(tokens, exprToken{kind: "op", text: two})
				i += 2
				continue
			}
			if strings.ContainsRune("+-*/%><!(),", ch) {
				tokens = append(tokens, exprToken{kind: "op", text: string(ch)})
				i++
				continue
			}
			return nil, fmt.Errorf("不支持的字符：%s", string(ch))
		}
	}
	return tokens, nil
}

func evalExpr(src string, vars map[string]string) (string, error) {
	tokens, err := tokenizeExpr(src)
	if err != nil {
		return "", err
	}
	p := &exprParser{tokens: tokens, vars: vars}
	value, err := p.parseOr()
	if err != nil {
		return "", err
	}
	if p.pos < len(p.tokens) {
		return "", fmt.Errorf("表达式存在多余内容：%s", p.tokens[p.pos].text)
	}
	return stringify(value), nil
}

func (p *exprParser) peek() *exprToken {
	if p.pos >= len(p.tokens) {
		return nil
	}
	return &p.tokens[p.pos]
}

func (p *exprParser) matchOp(ops ...string) string {
	tok := p.peek()
	if tok == nil || tok.kind != "op" {
		return ""
	}
	for _, op := range ops {
		if tok.text == op {
			p.pos++
			return op
		}
	}
	return ""
}

func (p *exprParser) parseOr() (any, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.matchOp("||") != "" {
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = toBool(left) || toBool(right)
	}
	return left, nil
}

func (p *exprParser) parseAnd() (any, error) {
	left, err := p.parseCompare()
	if err != nil {
		return nil, err
	}
	for p.matchOp("&&") != "" {
		right, err := p.parseCompare()
		if err != nil {
			return nil, err
		}
		left = toBool(left) && toBool(right)
	}
	return left, nil
}

func (p *exprParser) parseCompare() (any, error) {
	left, err := p.parseAdd()
	if err != nil {
		return nil, err
	}
	op := p.matchOp("==", "!=", ">=", "<=", ">", "<")
	if op == "" {
		return left, nil
	}
	right, err := p.parseAdd()
	if err != nil {
		return nil, err
	}
	switch op {
	case "==":
		return compareValues(left, right) == 0, nil
	case "!=":
		return compareValues(left, right) != 0, nil
	case ">":
		return compareValues(left, right) > 0, nil
	case "<":
		return compareValues(left, right) < 0, nil
	case ">=":
		return compareValues(left, right) >= 0, nil
	default:
		return compareValues(left, right) <= 0, nil
	}
}

func (p *exprParser) parseAdd() (any, error) {
	left, err := p.parseMul()
	if err != nil {
		return nil, err
	}
	for {
		op := p.matchOp("+", "-")
		if op == "" {
			return left, nil
		}
		right, err := p.parseMul()
		if err != nil {
			return nil, err
		}
		if op == "+" && (isString(left) || isString(right)) {
			left = stringify(left) + stringify(right)
			continue
		}
		ln, lok := toNumber(left)
		rn, rok := toNumber(right)
		if !lok || !rok {
			return nil, fmt.Errorf("算术运算需要数字")
		}
		if op == "+" {
			left = ln + rn
		} else {
			left = ln - rn
		}
	}
}

func (p *exprParser) parseMul() (any, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		op := p.matchOp("*", "/", "%")
		if op == "" {
			return left, nil
		}
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		ln, lok := toNumber(left)
		rn, rok := toNumber(right)
		if !lok || !rok {
			return nil, fmt.Errorf("算术运算需要数字")
		}
		switch op {
		case "*":
			left = ln * rn
		case "/":
			if rn == 0 {
				return nil, fmt.Errorf("除数不能为 0")
			}
			left = ln / rn
		default:
			if rn == 0 {
				return nil, fmt.Errorf("取模数不能为 0")
			}
			left = float64(int64(ln) % int64(rn))
		}
	}
}

func (p *exprParser) parseUnary() (any, error) {
	if p.matchOp("!") != "" {
		value, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return !toBool(value), nil
	}
	if p.matchOp("-") != "" {
		value, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		num, ok := toNumber(value)
		if !ok {
			return nil, fmt.Errorf("取负需要数字")
		}
		return -num, nil
	}
	return p.parsePrimary()
}

func (p *exprParser) parsePrimary() (any, error) {
	tok := p.peek()
	if tok == nil {
		return nil, fmt.Errorf("表达式不完整")
	}
	switch tok.kind {
	case "num":
		p.pos++
		num, err := strconv.ParseFloat(tok.text, 64)
		if err != nil {
			return nil, fmt.Errorf("数字格式有误：%s", tok.text)
		}
		return num, nil
	case "str":
		p.pos++
		return tok.text, nil
	case "ident":
		p.pos++
		name := tok.text
		if next := p.matchOp("("); next != "" {
			args := []any{}
			if p.matchOp(")") == "" {
				for {
					value, err := p.parseOr()
					if err != nil {
						return nil, err
					}
					args = append(args, value)
					if p.matchOp(",") != "" {
						continue
					}
					if p.matchOp(")") == "" {
						return nil, fmt.Errorf("函数 %s 缺少右括号", name)
					}
					break
				}
			}
			return callExprFunc(name, args)
		}
		switch name {
		case "true":
			return true, nil
		case "false":
			return false, nil
		case "nil", "null":
			return "", nil
		}
		if p.vars != nil {
			return p.vars[name], nil
		}
		return "", nil
	case "op":
		if tok.text == "(" {
			p.pos++
			value, err := p.parseOr()
			if err != nil {
				return nil, err
			}
			if p.matchOp(")") == "" {
				return nil, fmt.Errorf("缺少右括号")
			}
			return value, nil
		}
	}
	return nil, fmt.Errorf("无法解析：%s", tok.text)
}

func callExprFunc(name string, args []any) (any, error) {
	switch name {
	case "len":
		if len(args) != 1 {
			return nil, fmt.Errorf("len 需要 1 个参数")
		}
		return float64(len([]rune(stringify(args[0])))), nil
	case "upper":
		if len(args) != 1 {
			return nil, fmt.Errorf("upper 需要 1 个参数")
		}
		return strings.ToUpper(stringify(args[0])), nil
	case "lower":
		if len(args) != 1 {
			return nil, fmt.Errorf("lower 需要 1 个参数")
		}
		return strings.ToLower(stringify(args[0])), nil
	case "trim":
		if len(args) != 1 {
			return nil, fmt.Errorf("trim 需要 1 个参数")
		}
		return strings.TrimSpace(stringify(args[0])), nil
	case "num":
		if len(args) != 1 {
			return nil, fmt.Errorf("num 需要 1 个参数")
		}
		num, ok := toNumber(args[0])
		if !ok {
			return nil, fmt.Errorf("num 参数不是数字")
		}
		return num, nil
	case "str":
		if len(args) != 1 {
			return nil, fmt.Errorf("str 需要 1 个参数")
		}
		return stringify(args[0]), nil
	case "concat":
		var b strings.Builder
		for _, arg := range args {
			b.WriteString(stringify(arg))
		}
		return b.String(), nil
	case "contains":
		if len(args) != 2 {
			return nil, fmt.Errorf("contains 需要 2 个参数")
		}
		return strings.Contains(stringify(args[0]), stringify(args[1])), nil
	case "json_get":
		if len(args) != 2 {
			return nil, fmt.Errorf("json_get 需要 2 个参数")
		}
		return jsonGetText(stringify(args[0]), stringify(args[1]))
	default:
		return nil, fmt.Errorf("不支持的函数：%s", name)
	}
}

func jsonGetText(raw, path string) (string, error) {
	var data any
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return "", fmt.Errorf("JSON 解析失败")
	}
	current := data
	for _, part := range strings.Split(path, ".") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		switch node := current.(type) {
		case map[string]any:
			current = node[part]
		case []any:
			idx, err := strconv.Atoi(part)
			if err != nil || idx < 0 || idx >= len(node) {
				return "", fmt.Errorf("路径不存在：%s", path)
			}
			current = node[idx]
		default:
			return "", fmt.Errorf("路径不存在：%s", path)
		}
	}
	if current == nil {
		return "", nil
	}
	if text, ok := current.(string); ok {
		return text, nil
	}
	raw2, err := json.Marshal(current)
	if err != nil {
		return "", err
	}
	return string(raw2), nil
}

func stringify(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

func isString(value any) bool {
	_, ok := value.(string)
	return ok
}

func toNumber(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	case string:
		num, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return num, err == nil
	default:
		return 0, false
	}
}

func toBool(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		text := strings.TrimSpace(strings.ToLower(v))
		return text != "" && text != "false" && text != "0"
	default:
		return value != nil
	}
}

func compareValues(left, right any) int {
	ln, lok := toNumber(left)
	rn, rok := toNumber(right)
	if lok && rok {
		switch {
		case ln < rn:
			return -1
		case ln > rn:
			return 1
		default:
			return 0
		}
	}
	ls, rs := stringify(left), stringify(right)
	return strings.Compare(ls, rs)
}
