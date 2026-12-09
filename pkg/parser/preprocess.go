package parser

import (
	"strings"
	"unicode/utf8"
)

// StripProtocolMarkers strips `]]>openui:...` host marker lines and returns the last content section.
func StripProtocolMarkers(input string) string {
	if !strings.Contains(input, "]]>openui:") {
		return input
	}
	lines := strings.Split(input, "\n")
	type section struct {
		kind  string
		lines []string
	}
	var sections []section
	var current *section
	var beforeFirst []string

	for _, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		if strings.HasPrefix(line, "]]>openui:") {
			rest := line[len("]]>openui:"):]
			kind := ""
			for i := 0; i < len(rest); i++ {
				if rest[i] >= 'a' && rest[i] <= 'z' {
					kind += string(rest[i])
				} else {
					break
				}
			}
			if kind == "content" {
				sections = append(sections, section{kind: "content"})
				current = &sections[len(sections)-1]
			} else if kind == "end" {
				current = nil
			} else {
				sections = append(sections, section{kind: kind})
				current = &sections[len(sections)-1]
			}
		} else {
			if current != nil {
				current.lines = append(current.lines, line)
			} else if len(sections) == 0 {
				beforeFirst = append(beforeFirst, line)
			}
		}
	}

	if len(sections) > 0 {
		return strings.Join(sections[len(sections)-1].lines, "\n")
	}
	return strings.Join(beforeFirst, "\n")
}

// ExtractFences extracts OpenUI Lang code from markdown code fences if present.
func ExtractFences(input string) string {
	lines := strings.Split(input, "\n")
	hasFence := false
	inFence := false
	skipFence := false
	var fencedBlocks []string
	var currentBlock []string
	var outsideLines []string

	for _, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			rest := trimmed[3:]
			if inFence || !strings.Contains(rest, "```") {
				hasFence = true
				if !inFence {
					inFence = true
					fields := strings.Fields(rest)
					tag := ""
					if len(fields) > 0 {
						tag = fields[0]
					}
					skipFence = (tag == "openui-js")
					currentBlock = nil
					if !skipFence && strings.Contains(tag, "=") {
						currentBlock = append(currentBlock, rest)
					} else if !skipFence && tag != "" {
						after := strings.TrimSpace(rest[len(tag):])
						if strings.Contains(after, "=") {
							currentBlock = append(currentBlock, after)
						}
					}
				} else {
					inFence = false
					if !skipFence && len(currentBlock) > 0 {
						fencedBlocks = append(fencedBlocks, strings.Join(currentBlock, "\n"))
					}
					skipFence = false
					currentBlock = nil
				}
				continue
			}
		}
		if inFence {
			if !skipFence {
				currentBlock = append(currentBlock, line)
			}
		} else {
			outsideLines = append(outsideLines, line)
		}
	}

	if inFence && !skipFence && len(currentBlock) > 0 {
		fencedBlocks = append(fencedBlocks, strings.Join(currentBlock, "\n"))
	}

	if hasFence && len(fencedBlocks) > 0 {
		return strings.Join(fencedBlocks, "\n")
	}
	if hasFence && len(outsideLines) > 0 {
		return strings.Join(outsideLines, "\n")
	}
	return input
}

// StripComments removes // and # comments outside string literals.
func StripComments(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	var inStr byte
	esc := false

	for i := 0; i < len(input); i++ {
		c := input[i]
		if esc {
			out.WriteByte(c)
			esc = false
			continue
		}
		if inStr != 0 {
			out.WriteByte(c)
			if c == '\\' {
				esc = true
			} else if c == inStr {
				inStr = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inStr = c
			out.WriteByte(c)
			continue
		}
		if c == '#' || (c == '/' && i+1 < len(input) && input[i+1] == '/') {
			for i < len(input) && input[i] != '\n' {
				i++
			}
			if i < len(input) && input[i] == '\n' {
				out.WriteByte('\n')
			}
			continue
		}
		out.WriteByte(c)
	}
	return out.String()
}

// AutoClose closes unclosed strings and brackets for safe incremental streaming parses.
func AutoClose(input string) (string, bool) {
	var stack []byte
	var inStr byte
	esc := false

	for i := 0; i < len(input); i++ {
		c := input[i]
		if esc {
			esc = false
			continue
		}
		if inStr != 0 {
			if c == '\\' {
				esc = true
			} else if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			inStr = c
		case '(', '[', '{':
			stack = append(stack, c)
		case ')':
			if len(stack) > 0 && stack[len(stack)-1] == '(' {
				stack = stack[:len(stack)-1]
			}
		case ']':
			if len(stack) > 0 && stack[len(stack)-1] == '[' {
				stack = stack[:len(stack)-1]
			}
		case '}':
			if len(stack) > 0 && stack[len(stack)-1] == '{' {
				stack = stack[:len(stack)-1]
			}
		}
	}

	incomplete := inStr != 0 || len(stack) > 0
	if !incomplete {
		return input, false
	}

	safeInput := trimIncompleteTrailingUTF8(input)
	var out strings.Builder
	out.WriteString(safeInput)
	if inStr != 0 {
		if esc {
			out.WriteByte('\\')
		}
		out.WriteByte(inStr)
	}
	for j := len(stack) - 1; j >= 0; j-- {
		switch stack[j] {
		case '(':
			out.WriteByte(')')
		case '[':
			out.WriteByte(']')
		case '{':
			out.WriteByte('}')
		}
	}
	return out.String(), true
}

// trimIncompleteTrailingUTF8 removes a partial multi-byte UTF-8 sequence at the end of a stream buffer.
func trimIncompleteTrailingUTF8(s string) string {
	n := len(s)
	if n == 0 {
		return s
	}
	// Check up to the last 3 bytes for a UTF-8 lead byte whose rune isn't complete yet.
	limit := n - 4
	if limit < 0 {
		limit = 0
	}
	for i := n - 1; i >= limit; i-- {
		b := s[i]
		if b < 0x80 {
			return s
		}
		if utf8.RuneStart(b) {
			if !utf8.FullRuneInString(s[i:]) {
				return s[:i]
			}
			return s
		}
	}
	return s
}
