package parser

// Node represents an instantiated OpenUI component call.
type Node struct {
	Type     string
	Args     []any
	Bindings map[int]string // 0-based arg index -> "$varName"
}

// Arg returns the argument at idx or nil if out of range.
func (n *Node) Arg(idx int) any {
	if n == nil || idx < 0 || idx >= len(n.Args) {
		return nil
	}
	return n.Args[idx]
}

// ArgString returns the string representation of arg at idx, or fallback if nil.
func (n *Node) ArgString(idx int, fallback string) string {
	v := n.Arg(idx)
	if v == nil {
		return fallback
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fallback
}

// ActionStep represents a single step inside an OpenUI Action expression.
type ActionStep struct {
	Type    string // "ToAssistant", "OpenUrl", "Set", "Reset", "Run", "Custom"
	Message string
	Context any
	URL     string
	Var     string
	Value   any
	Vars    []string
	Target  string
	Name    string
	Args    []any
}

// Action represents a sequence of ActionSteps.
type Action struct {
	Steps []ActionStep
}

// QuerySpec describes a Query(tool, args, defaults, refreshSeconds?) statement.
type QuerySpec struct {
	ID             string
	Tool           string
	Args           map[string]any
	Defaults       any
	RefreshSeconds float64
	StateDeps      []string
	ArgsSignature  string
}

// MutationSpec describes a Mutation(tool, args) statement.
type MutationSpec struct {
	ID   string
	Tool string
	Args map[string]any
}

// ParseResult holds the evaluated OpenUI Lang program tree and reactive state.
type ParseResult struct {
	Root          *Node
	State         map[string]any
	StateDefaults map[string]any
	Queries       []QuerySpec
	Mutations     []MutationSpec
	Unresolved    []string
	Incomplete    bool
}
