// 装修模板中的表达式能力：路径取值、文本插值、条件判断。
// 不使用 eval / new Function，表达式长度限制 500 字符，解析失败一律安全降级。

/** 表达式最大长度（防止超长输入拖垮解析器） */
const MAX_EXPRESSION_LENGTH = 500

/** 按 a.b.c 或 a.0.b 读取嵌套值，路径不存在返回 undefined。 */
export function getByPath(scope: Record<string, unknown>, path: string): unknown {
  if (!scope || typeof path !== 'string') return undefined
  const segments = path
    .replace(/\[(\d+)\]/g, '.$1')
    .split('.')
    .map((item) => item.trim())
    .filter(Boolean)
  if (!segments.length) return undefined
  let current: unknown = scope
  for (const segment of segments) {
    if (current === null || current === undefined) return undefined
    if (typeof current !== 'object') return undefined
    current = (current as Record<string, unknown>)[segment]
  }
  return current
}

/** 把值转成插值文本：null/undefined 变空串，其它转字符串。 */
function toText(value: unknown): string {
  if (value === undefined || value === null) return ''
  return String(value)
}

/** 替换 {{ path }} 占位符；非字符串原样返回，不做 HTML 转义。 */
export function interpolate(template: string, scope: Record<string, unknown>): string {
  if (typeof template !== 'string') return template as unknown as string
  return template.replace(/\{\{\s*([^{}]+?)\s*\}\}/g, (_, rawPath: string) => toText(getByPath(scope, rawPath)))
}

type TokenType = 'num' | 'str' | 'ident' | 'op' | 'lparen' | 'rparen'

interface Token {
  type: TokenType
  value: string
}

type Node =
  | { kind: 'literal'; value: unknown }
  | { kind: 'path'; path: string }
  | { kind: 'not'; arg: Node }
  | { kind: 'binary'; op: string; left: Node; right: Node }

/** 解析失败时抛出内部错误，由 evaluate 统一兜底。 */
class ExpressionError extends Error {}

function isIdentStart(char: string): boolean {
  return /[A-Za-z_$]/.test(char)
}

function isIdentChar(char: string): boolean {
  return /[A-Za-z0-9_$]/.test(char)
}

function tokenize(input: string): Token[] {
  const tokens: Token[] = []
  let index = 0
  while (index < input.length) {
    const char = input[index]
    if (/\s/.test(char)) {
      index += 1
      continue
    }
    if (char === '(' || char === ')') {
      tokens.push({ type: char === '(' ? 'lparen' : 'rparen', value: char })
      index += 1
      continue
    }
    if (char === '"' || char === "'") {
      const quote = char
      let value = ''
      index += 1
      while (index < input.length && input[index] !== quote) {
        const current = input[index]
        if (current === '\\' && index + 1 < input.length) {
          const next = input[index + 1]
          value += next === 'n' ? '\n' : next === 't' ? '\t' : next
          index += 2
          continue
        }
        value += current
        index += 1
      }
      if (index >= input.length) throw new ExpressionError('字符串未闭合')
      index += 1
      tokens.push({ type: 'str', value })
      continue
    }
    if (/[0-9]/.test(char) || (char === '-' && /[0-9]/.test(input[index + 1] || ''))) {
      const start = index
      index += 1
      while (index < input.length && /[0-9.]/.test(input[index])) index += 1
      tokens.push({ type: 'num', value: input.slice(start, index) })
      continue
    }
    if (isIdentStart(char)) {
      const start = index
      index += 1
      while (index < input.length) {
        const current = input[index]
        if (isIdentChar(current) || (current === '.' && isIdentChar(input[index + 1] || ''))) {
          index += 1
          continue
        }
        break
      }
      tokens.push({ type: 'ident', value: input.slice(start, index) })
      continue
    }
    const pair = input.slice(index, index + 3)
    const two = input.slice(index, index + 2)
    if (pair === '===' || pair === '!==') {
      tokens.push({ type: 'op', value: pair })
      index += 3
      continue
    }
    if (['==', '!=', '>=', '<=', '&&', '||'].includes(two)) {
      tokens.push({ type: 'op', value: two })
      index += 2
      continue
    }
    if (['!', '>', '<'].includes(char)) {
      tokens.push({ type: 'op', value: char })
      index += 1
      continue
    }
    throw new ExpressionError(`不支持的字符：${char}`)
  }
  return tokens
}

class Parser {
  private index = 0

  constructor(private readonly tokens: Token[]) {}

  parse(): Node {
    const node = this.parseOr()
    if (this.index < this.tokens.length) throw new ExpressionError('表达式存在多余内容')
    return node
  }

  private peek(): Token | undefined {
    return this.tokens[this.index]
  }

  private matchOp(...ops: string[]): string | null {
    const token = this.peek()
    if (token && token.type === 'op' && ops.includes(token.value)) {
      this.index += 1
      return token.value
    }
    return null
  }

  private parseOr(): Node {
    let left = this.parseAnd()
    let op = this.matchOp('||')
    while (op) {
      const right = this.parseAnd()
      left = { kind: 'binary', op, left, right }
      op = this.matchOp('||')
    }
    return left
  }

  private parseAnd(): Node {
    let left = this.parseEquality()
    let op = this.matchOp('&&')
    while (op) {
      const right = this.parseEquality()
      left = { kind: 'binary', op, left, right }
      op = this.matchOp('&&')
    }
    return left
  }

  private parseEquality(): Node {
    let left = this.parseRelational()
    let op = this.matchOp('==', '!=', '===', '!==')
    while (op) {
      const right = this.parseRelational()
      left = { kind: 'binary', op, left, right }
      op = this.matchOp('==', '!=', '===', '!==')
    }
    return left
  }

  private parseRelational(): Node {
    let left = this.parseUnary()
    let op = this.matchOp('>', '<', '>=', '<=')
    while (op) {
      const right = this.parseUnary()
      left = { kind: 'binary', op, left, right }
      op = this.matchOp('>', '<', '>=', '<=')
    }
    return left
  }

  private parseUnary(): Node {
    if (this.matchOp('!')) {
      return { kind: 'not', arg: this.parseUnary() }
    }
    return this.parsePrimary()
  }

  private parsePrimary(): Node {
    const token = this.peek()
    if (!token) throw new ExpressionError('表达式不完整')
    if (token.type === 'lparen') {
      this.index += 1
      const node = this.parseOr()
      const closing = this.peek()
      if (!closing || closing.type !== 'rparen') throw new ExpressionError('括号未闭合')
      this.index += 1
      return node
    }
    if (token.type === 'num') {
      this.index += 1
      return { kind: 'literal', value: Number(token.value) }
    }
    if (token.type === 'str') {
      this.index += 1
      return { kind: 'literal', value: token.value }
    }
    if (token.type === 'ident') {
      this.index += 1
      if (token.value === 'true') return { kind: 'literal', value: true }
      if (token.value === 'false') return { kind: 'literal', value: false }
      if (token.value === 'null') return { kind: 'literal', value: null }
      return { kind: 'path', path: token.value }
    }
    throw new ExpressionError('表达式语法错误')
  }
}

function numeric(value: unknown): number | null {
  if (typeof value === 'number') return Number.isFinite(value) ? value : null
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    return Number.isFinite(parsed) ? parsed : null
  }
  return null
}

function looseEqual(left: unknown, right: unknown): boolean {
  if (left === right) return true
  if (left === null || left === undefined || right === null || right === undefined) return false
  const leftNum = numeric(left)
  const rightNum = numeric(right)
  if (leftNum !== null && rightNum !== null) return leftNum === rightNum
  return String(left) === String(right)
}

function compare(op: string, left: unknown, right: unknown): boolean {
  const leftNum = numeric(left)
  const rightNum = numeric(right)
  if (leftNum !== null && rightNum !== null) {
    if (op === '>') return leftNum > rightNum
    if (op === '<') return leftNum < rightNum
    if (op === '>=') return leftNum >= rightNum
    return leftNum <= rightNum
  }
  const a = String(left ?? '')
  const b = String(right ?? '')
  if (op === '>') return a > b
  if (op === '<') return a < b
  if (op === '>=') return a >= b
  return a <= b
}

function evaluateNode(node: Node, scope: Record<string, unknown>): unknown {
  switch (node.kind) {
    case 'literal':
      return node.value
    case 'path':
      return getByPath(scope, node.path)
    case 'not':
      return !evaluateNode(node.arg, scope)
    case 'binary': {
      // 短路求值：保持 JS 的 && / || 语义
      const left = evaluateNode(node.left, scope)
      if (node.op === '&&') return left ? evaluateNode(node.right, scope) : left
      if (node.op === '||') return left ? left : evaluateNode(node.right, scope)
      const right = evaluateNode(node.right, scope)
      if (node.op === '==' || node.op === '===') return looseEqual(left, right)
      if (node.op === '!=' || node.op === '!==') return !looseEqual(left, right)
      return compare(node.op, left, right)
    }
    default:
      return undefined
  }
}

/** 计算表达式结果；输入非法或解析失败时返回 undefined，绝不抛异常。 */
export function evaluate(expr: string, scope: Record<string, unknown>): unknown {
  if (typeof expr !== 'string') return undefined
  const source = expr.trim()
  if (!source || source.length > MAX_EXPRESSION_LENGTH) return undefined
  try {
    const ast = new Parser(tokenize(source)).parse()
    return evaluateNode(ast, scope || {})
  } catch {
    return undefined
  }
}

/** 条件判断：空表达式视为 true；解析失败或不支持语法返回 false。 */
export function evalCondition(expr: string | undefined | null, scope: Record<string, unknown>): boolean {
  if (expr === undefined || expr === null) return true
  if (typeof expr !== 'string' || !expr.trim()) return true
  return Boolean(evaluate(expr, scope))
}
