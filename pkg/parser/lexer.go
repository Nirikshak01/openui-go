package parser

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

type TokenType string

const (
	TokIdent    TokenType = "Ident"
	TokType     TokenType = "Type"
	TokStateVar TokenType = "StateVar"
	TokFuncName TokenType = "FuncName"
	TokString   TokenType = "String"
	TokNumber   TokenType = "Number"
	TokBool     TokenType = "Bool"
	TokNull     TokenType = "Null"
	TokNewline  TokenType = "Newline"
	TokEquals   TokenType = "Equals"
	TokEq       TokenType = "Eq"
	TokNeq      TokenType = "Neq"
	TokGt       TokenType = "Gt"
	TokLt       TokenType = "Lt"
	TokGte      TokenType = "Gte"
	TokLte      TokenType = "Lte"
	TokAnd      TokenType = "And"
	TokOr       TokenType = "Or"
	TokPlus     TokenType = "Plus"
	TokMinus    TokenType = "Minus"
	TokStar     TokenType = "Star"
	TokSlash    TokenType = "Slash"
	TokPercent  TokenType = "Percent"
	TokBang     TokenType = "Bang"
	TokQuestion TokenType = "Question"
	TokColon    TokenType = "Colon"
	TokDot      TokenType = "Dot"
	TokComma    TokenType = "Comma"
	TokLParen   TokenType = "LParen"
	TokRParen   TokenType = "RParen"
	TokLBrack   TokenType = "LBrack"
	TokRBrack   TokenType = "RBrack"
	TokLBrace   TokenType = "LBrace"
	TokRBrace   TokenType = "RBrace"
	TokEOF      TokenType = "EOF"
)

type Token struct {
	T    TokenType
	Str  string
	Num  float64
	Bool bool
}

func isAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isUpper(b byte) bool {
	return b >= 'A' && b <= 'Z'
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isAlnum(b byte) bool {
	return isAlpha(b) || isDigit(b)
}

func decodeString(input string, start int, quote byte) (string, int) {
	var buf strings.Builder
	i := start + 1
	for i < len(input) {
		c := input[i]
		if c == quote {
			return buf.String(), i + 1
		}
		if c == '\\' && i+1 < len(input) {
			nxt := input[i+1]
			switch nxt {
			case 'n':
				buf.WriteByte('\n')
				i += 2
			case 't':
				buf.WriteByte('\t')
				i += 2
			case 'r':
				buf.WriteByte('\r')
				i += 2
			case '\\', '"', '\'', '/':
				buf.WriteByte(nxt)
				i += 2
			case 'u':
				if i+6 <= len(input) {
					if cp, err := strconv.ParseUint(input[i+2:i+6], 16, 32); err == nil {
						var tmp [4]byte
						n := utf8.EncodeRune(tmp[:], rune(cp))
						buf.Write(tmp[:n])
						i += 6
						continue
					}
				}
				buf.WriteString(`\u`)
				i += 2
			default:
				buf.WriteByte(nxt)
				i += 2
			}
			continue
		}
		buf.WriteByte(c)
		i++
	}
	return buf.String(), len(input)
}

func isPrevValue(toks []Token) bool {
	if len(toks) == 0 {
		return false
	}
	switch toks[len(toks)-1].T {
	case TokNumber, TokString, TokBool, TokNull, TokIdent, TokType, TokStateVar, TokRParen, TokRBrack:
		return true
	}
	return false
}

// Tokenize converts prepared OpenUI Lang source into a slice of Tokens.
func Tokenize(input string) []Token {
	var toks []Token
	i := 0
	n := len(input)

	for i < n {
		c := input[i]
		switch c {
		case ' ', '\t', '\r':
			i++
		case '\n':
			toks = append(toks, Token{T: TokNewline, Str: "\n"})
			i++
		case '"', '\'':
			s, nxt := decodeString(input, i, c)
			toks = append(toks, Token{T: TokString, Str: s})
			i = nxt
		case '$':
			j := i + 1
			if j < n && isAlpha(input[j]) {
				for j < n && isAlnum(input[j]) {
					j++
				}
				toks = append(toks, Token{T: TokStateVar, Str: input[i:j]})
				i = j
			} else {
				i++
			}
		case '@':
			j := i + 1
			if j < n && isAlpha(input[j]) {
				for j < n && isAlnum(input[j]) {
					j++
				}
				toks = append(toks, Token{T: TokFuncName, Str: input[i+1 : j]})
				i = j
			} else {
				i++
			}
		default:
			if isDigit(c) || (c == '-' && i+1 < n && isDigit(input[i+1]) && !isPrevValue(toks)) {
				j := i
				if input[j] == '-' {
					j++
				}
				for j < n && isDigit(input[j]) {
					j++
				}
				if j+1 < n && input[j] == '.' && isDigit(input[j+1]) {
					j++
					for j < n && isDigit(input[j]) {
						j++
					}
				}
				if j < n && (input[j] == 'e' || input[j] == 'E') {
					ej := j + 1
					if ej < n && (input[ej] == '+' || input[ej] == '-') {
						ej++
					}
					if ej < n && isDigit(input[ej]) {
						j = ej
						for j < n && isDigit(input[j]) {
							j++
						}
					}
				}
				val, _ := strconv.ParseFloat(input[i:j], 64)
				toks = append(toks, Token{T: TokNumber, Str: input[i:j], Num: val})
				i = j
			} else if isAlpha(c) {
				j := i + 1
				for j < n && isAlnum(input[j]) {
					j++
				}
				word := input[i:j]
				switch word {
				case "true":
					toks = append(toks, Token{T: TokBool, Str: word, Bool: true})
				case "false":
					toks = append(toks, Token{T: TokBool, Str: word, Bool: false})
				case "null":
					toks = append(toks, Token{T: TokNull, Str: word})
				default:
					if isUpper(word[0]) {
						toks = append(toks, Token{T: TokType, Str: word})
					} else {
						toks = append(toks, Token{T: TokIdent, Str: word})
					}
				}
				i = j
			} else {
				two := ""
				if i+1 < n {
					two = input[i : i+2]
				}
				switch two {
				case "==":
					toks = append(toks, Token{T: TokEq, Str: "=="})
					i += 2
				case "!=":
					toks = append(toks, Token{T: TokNeq, Str: "!="})
					i += 2
				case ">=":
					toks = append(toks, Token{T: TokGte, Str: ">="})
					i += 2
				case "<=":
					toks = append(toks, Token{T: TokLte, Str: "<="})
					i += 2
				case "&&":
					toks = append(toks, Token{T: TokAnd, Str: "&&"})
					i += 2
				case "||":
					toks = append(toks, Token{T: TokOr, Str: "||"})
					i += 2
				default:
					switch c {
					case '=':
						toks = append(toks, Token{T: TokEquals, Str: "="})
					case '&':
						toks = append(toks, Token{T: TokAnd, Str: "&&"})
					case '|':
						toks = append(toks, Token{T: TokOr, Str: "||"})
					case '>':
						toks = append(toks, Token{T: TokGt, Str: ">"})
					case '<':
						toks = append(toks, Token{T: TokLt, Str: "<"})
					case '+':
						toks = append(toks, Token{T: TokPlus, Str: "+"})
					case '-':
						toks = append(toks, Token{T: TokMinus, Str: "-"})
					case '*':
						toks = append(toks, Token{T: TokStar, Str: "*"})
					case '/':
						toks = append(toks, Token{T: TokSlash, Str: "/"})
					case '%':
						toks = append(toks, Token{T: TokPercent, Str: "%"})
					case '!':
						toks = append(toks, Token{T: TokBang, Str: "!"})
					case '?':
						toks = append(toks, Token{T: TokQuestion, Str: "?"})
					case ':':
						toks = append(toks, Token{T: TokColon, Str: ":"})
					case '.':
						toks = append(toks, Token{T: TokDot, Str: "."})
					case ',':
						toks = append(toks, Token{T: TokComma, Str: ","})
					case '(':
						toks = append(toks, Token{T: TokLParen, Str: "("})
					case ')':
						toks = append(toks, Token{T: TokRParen, Str: ")"})
					case '[':
						toks = append(toks, Token{T: TokLBrack, Str: "["})
					case ']':
						toks = append(toks, Token{T: TokRBrack, Str: "]"})
					case '{':
						toks = append(toks, Token{T: TokLBrace, Str: "{"})
					case '}':
						toks = append(toks, Token{T: TokRBrace, Str: "}"})
					}
					i++
				}
			}
		}
	}

	toks = append(toks, Token{T: TokEOF})
	return toks
}
