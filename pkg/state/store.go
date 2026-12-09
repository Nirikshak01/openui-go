package state

import (
	"fmt"
	"strings"
	"sync"

	"github.com/openui-hackathon/openui-go/pkg/parser"
)

// FieldEntry tracks a single interactive input/select/checkbox/slider field.
type FieldEntry struct {
	Name          string
	Value         any
	ComponentType string
	Rules         map[string]any
	BindingVar    string
}

// ModalAction represents an action button inside a detail modal.
type ModalAction struct {
	Label   string
	Variant string
	Action  *parser.Action
}

// ModalState holds the currently open detail modal / inspect drawer.
type ModalState struct {
	Open        bool
	Title       string
	Subtitle    string
	ImageURL    string
	ImageAlt    string
	OpenURL     string
	Description string
	Meta        []ModalMetaItem
	BodyNodes   []any
	Actions     []ModalAction
	ReturnFocus int
	StateVar    string // optional $var bound to declarative Modal(title, $open, children)
}

// ModalMetaItem is a key/value badge or field shown in a detail modal.
type ModalMetaItem struct {
	Key   string
	Value string
}

// ActionEffect describes side effects produced by running an ActionStep.
type ActionEffect struct {
	NeedsReparse bool
	Toast        string
	CopyText     string
	OpenURL      string
	RunTarget    string
	AssistantMsg string
	AssistantCtx any
	FormName     string
}

// Store holds reactive OpenUI Lang state, form state, validation errors, and modal state.
type Store struct {
	mu               sync.RWMutex
	Vars             map[string]any
	Defaults         map[string]any
	FormState        map[string]map[string]FieldEntry
	PageFields       map[string]FieldEntry
	ValidationErrors map[string]string
	Modal            ModalState
}

// NewStore creates a new reactive state store.
func NewStore(vars map[string]any) *Store {
	if vars == nil {
		vars = make(map[string]any)
	}
	return &Store{
		Vars:             vars,
		Defaults:         make(map[string]any),
		FormState:        make(map[string]map[string]FieldEntry),
		PageFields:       make(map[string]FieldEntry),
		ValidationErrors: make(map[string]string),
	}
}

// SyncFromParse updates Vars and Defaults from a ParseResult without dropping user edits.
func (s *Store) SyncFromParse(res parser.ParseResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if res.State != nil {
		s.Vars = res.State
	}
	if res.StateDefaults != nil {
		s.Defaults = res.StateDefaults
	}
}

// GetVar returns a state variable safely.
func (s *Store) GetVar(name string) (any, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.Vars[name]
	return v, ok
}

// SetVar writes a state variable safely.
func (s *Store) SetVar(name string, val any) {
	if name == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Vars[name] = val
}

// ResetVar restores a state variable to its declared default (or deletes it).
func (s *Store) ResetVar(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if def, ok := s.Defaults[name]; ok {
		s.Vars[name] = deepCopy(def)
	} else {
		delete(s.Vars, name)
	}
}

// OpenInspectModal opens the detail modal from Inspect/OpenModal arguments or object data.
func (s *Store) OpenInspectModal(title string, data any, returnFocus int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	m := ModalState{
		Open:        true,
		Title:       title,
		ReturnFocus: returnFocus,
	}
	if obj, ok := data.(map[string]any); ok {
		if t, ok := obj["title"].(string); ok && t != "" {
			m.Title = t
		} else if n, ok := obj["name"].(string); ok && n != "" && m.Title == "" {
			m.Title = n
		}
		for _, k := range []string{"subtitle", "tagline", "studio", "author", "genre"} {
			if v, ok := obj[k]; ok && v != nil && fmt.Sprint(v) != "" {
				m.Subtitle = fmt.Sprint(v)
				break
			}
		}
		for _, k := range []string{"image", "poster", "cover", "src", "thumbnail", "avatar"} {
			if v, ok := obj[k].(string); ok && v != "" {
				m.ImageURL = v
				m.ImageAlt = m.Title
				break
			}
		}
		for _, k := range []string{"url", "link", "mal_url", "html_url", "homepage", "website", "href"} {
			if v, ok := obj[k].(string); ok && (strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://")) {
				m.OpenURL = v
				break
			}
		}
		for _, k := range []string{"description", "synopsis", "summary", "overview", "bio", "tagline"} {
			if v, ok := obj[k].(string); ok && v != "" {
				m.Description = v
				break
			}
		}
		skip := map[string]bool{
			"title": true, "name": true, "image": true, "poster": true, "cover": true,
			"src": true, "thumbnail": true, "avatar": true, "description": true,
			"synopsis": true, "summary": true, "overview": true, "bio": true,
			"url": true, "link": true, "mal_url": true, "html_url": true,
			"homepage": true, "website": true, "href": true,
		}
		for k, v := range obj {
			if skip[k] || v == nil {
				continue
			}
			m.Meta = append(m.Meta, ModalMetaItem{Key: k, Value: fmt.Sprint(v)})
		}
	} else if data != nil {
		m.Description = fmt.Sprint(data)
	}
	if m.Title == "" {
		m.Title = "Details"
	}
	s.Modal = m
}

// CloseModal closes the active modal and returns the focus index to restore.
func (s *Store) CloseModal() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.Modal.ReturnFocus
	if s.Modal.StateVar != "" {
		s.Vars[s.Modal.StateVar] = false
	}
	s.Modal = ModalState{}
	return prev
}

// ApplyStep executes a single local state or UI ActionStep and returns any resulting effect.
func (s *Store) ApplyStep(step parser.ActionStep, formName string, currentFocus int) ActionEffect {
	eff := ActionEffect{FormName: formName}
	switch step.Type {
	case "Set", "SetState":
		if step.Var != "" {
			s.SetVar(step.Var, step.Value)
			eff.NeedsReparse = true
			eff.Toast = fmt.Sprintf("✓ Updated %s", strings.TrimPrefix(step.Var, "$"))
		}

	case "Toggle", "ToggleState":
		if step.Var != "" {
			cur, _ := s.GetVar(step.Var)
			b, _ := cur.(bool)
			s.SetVar(step.Var, !b)
			eff.NeedsReparse = true
			stateLabel := "OFF"
			if !b {
				stateLabel = "ON"
			}
			eff.Toast = fmt.Sprintf("✓ %s: %s", strings.TrimPrefix(step.Var, "$"), stateLabel)
		}

	case "Increment":
		if step.Var != "" {
			cur, _ := s.GetVar(step.Var)
			num := toFloat(cur)
			delta := 1.0
			if step.Value != nil {
				delta = toFloat(step.Value)
			}
			next := num + delta
			s.SetVar(step.Var, next)
			eff.NeedsReparse = true
			eff.Toast = fmt.Sprintf("✓ %s → %g", strings.TrimPrefix(step.Var, "$"), next)
		}

	case "AppendItem":
		if step.Var != "" {
			cur, _ := s.GetVar(step.Var)
			arr, _ := cur.([]any)
			next := make([]any, len(arr)+1)
			copy(next, arr)
			next[len(arr)] = step.Value
			s.SetVar(step.Var, next)
			eff.NeedsReparse = true
			eff.Toast = fmt.Sprintf("✓ Added item (%d total)", len(next))
		}

	case "RemoveItem":
		if step.Var != "" {
			cur, _ := s.GetVar(step.Var)
			arr, _ := cur.([]any)
			var next []any
			target := fmt.Sprint(step.Value)
			removed := false
			for i, item := range arr {
				if idx, ok := step.Value.(float64); ok && float64(i) == idx {
					removed = true
					continue
				}
				if !removed && fmt.Sprint(item) == target {
					removed = true
					continue
				}
				next = append(next, item)
			}
			if next == nil {
				next = []any{}
			}
			s.SetVar(step.Var, next)
			eff.NeedsReparse = true
			eff.Toast = fmt.Sprintf("✓ Removed item (%d left)", len(next))
		}

	case "Reset":
		for _, v := range step.Vars {
			s.ResetVar(v)
		}
		eff.NeedsReparse = true
		eff.Toast = "↺ State reset"

	case "OpenModal", "Inspect":
		title := step.Message
		var payload any = step.Context
		if len(step.Args) > 0 && title == "" {
			if st, ok := step.Args[0].(string); ok {
				title = st
				if len(step.Args) > 1 {
					payload = step.Args[1]
				}
			} else {
				payload = step.Args[0]
			}
		}
		s.OpenInspectModal(title, payload, currentFocus)
		eff.Toast = "Inspecting " + s.Modal.Title

	case "CloseModal":
		s.CloseModal()
		eff.NeedsReparse = true

	case "CopyToClipboard":
		txt := step.Message
		if txt == "" && len(step.Args) > 0 {
			txt = fmt.Sprint(step.Args[0])
		}
		eff.CopyText = txt
		eff.Toast = "✓ Copied to clipboard"

	case "OpenUrl":
		eff.OpenURL = step.URL

	case "Run":
		eff.RunTarget = step.Target

	case "ToAssistant", "Prompt", "Submit", "SendAction":
		eff.AssistantMsg = step.Message
		eff.AssistantCtx = step.Context
	}
	return eff
}

// BuildFormState builds the OpenUI ActionEvent formState payload.
func (s *Store) BuildFormState(formName string) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if formName != "" {
		if fields, ok := s.FormState[formName]; ok {
			inner := make(map[string]any, len(fields))
			for k, fe := range fields {
				inner[k] = map[string]any{"value": fe.Value, "componentType": fe.ComponentType}
			}
			return map[string]any{formName: inner}
		}
	}
	out := make(map[string]any)
	for k, v := range s.Vars {
		out[k] = v
	}
	for k, fe := range s.PageFields {
		out[k] = map[string]any{"value": fe.Value, "componentType": fe.ComponentType}
	}
	return out
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

func deepCopy(v any) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = deepCopy(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = deepCopy(val)
		}
		return out
	}
	return v
}
