package parser

import "strings"

// MergePatch merges an OpenUI Lang 1.0 incremental edit patch into currentProgram
// per Section 7 of the OpenUI 1.0 specification:
// - Existing statement names are replaced in-place; new names are appended.
// - `name = null` deletes that statement (state declarations included).
// - Statements unreachable from `root` are pruned (state/query/mutation statements kept).
func MergePatch(currentProgram, patchText string) string {
	curPrep := StripComments(ExtractFences(StripProtocolMarkers(currentProgram)))
	patchPrep := StripComments(ExtractFences(StripProtocolMarkers(patchText)))

	curStmts := extractRawStatementsText(curPrep)
	patchStmts := extractRawStatementsText(patchPrep)

	if len(patchStmts) == 0 {
		return strings.TrimSpace(curPrep)
	}

	var order []string
	byName := make(map[string]rawTextStmt)
	for _, st := range curStmts {
		if _, exists := byName[st.id]; !exists {
			order = append(order, st.id)
		}
		byName[st.id] = st
	}

	for _, pst := range patchStmts {
		if strings.TrimSpace(pst.rhs) == "null" {
			delete(byName, pst.id)
			continue
		}
		if _, exists := byName[pst.id]; !exists {
			order = append(order, pst.id)
		}
		byName[pst.id] = pst
	}

	// Build pruned list keeping order, removing unreachable non-state statements when root exists.
	_, hasRoot := byName["root"]
	reachable := make(map[string]bool)
	if hasRoot {
		markReachable("root", byName, reachable)
	}

	var out []string
	for _, id := range order {
		st, ok := byName[id]
		if !ok {
			continue
		}
		isState := strings.HasPrefix(id, "$")
		isQueryOrMut := strings.HasPrefix(strings.TrimSpace(st.rhs), "Query(") || strings.HasPrefix(strings.TrimSpace(st.rhs), "Mutation(")
		if hasRoot && !isState && !isQueryOrMut && !reachable[id] {
			continue
		}
		out = append(out, st.id+" = "+st.rhs)
	}
	return strings.Join(out, "\n")
}

type rawTextStmt struct {
	id  string
	rhs string
}

func extractRawStatementsText(src string) []rawTextStmt {
	lines := strings.Split(src, "\n")
	var stmts []rawTextStmt
	i := 0
	for i < len(lines) {
		line := strings.TrimSpace(lines[i])
		eqIdx := strings.IndexByte(line, '=')
		if eqIdx <= 0 || (eqIdx+1 < len(line) && line[eqIdx+1] == '=') {
			i++
			continue
		}
		lhs := strings.TrimSpace(line[:eqIdx])
		if !isValidStmtName(lhs) {
			i++
			continue
		}
		var rhsBuf strings.Builder
		rhsBuf.WriteString(strings.TrimSpace(line[eqIdx+1:]))
		for j := i + 1; j < len(lines); j++ {
			curClosed, incomplete := AutoClose(rhsBuf.String())
			_ = curClosed
			nextTrim := strings.TrimSpace(lines[j])
			if !incomplete && !strings.HasPrefix(nextTrim, "?") && !strings.HasPrefix(nextTrim, ":") {
				break
			}
			rhsBuf.WriteByte('\n')
			rhsBuf.WriteString(lines[j])
			i = j
		}
		stmts = append(stmts, rawTextStmt{id: lhs, rhs: strings.TrimSpace(rhsBuf.String())})
		i++
	}
	return stmts
}

func isValidStmtName(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '$' {
		s = s[1:]
		if s == "" {
			return false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

func markReachable(id string, byName map[string]rawTextStmt, seen map[string]bool) {
	if seen[id] {
		return
	}
	st, ok := byName[id]
	if !ok {
		return
	}
	seen[id] = true
	toks := Tokenize(st.rhs)
	for _, tok := range toks {
		if tok.T == TokIdent || tok.T == TokType {
			if _, exists := byName[tok.Str]; exists {
				markReachable(tok.Str, byName, seen)
			}
		}
	}
}
