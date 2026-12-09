package state

import (
	"testing"

	"github.com/openui-hackathon/openui-go/pkg/parser"
)

func TestStoreActionMutationsAndModal(t *testing.T) {
	st := NewStore(map[string]any{
		"$flag":  false,
		"$count": float64(2),
		"$items": []any{"a"},
	})
	st.Defaults["$count"] = float64(0)

	eff := st.ApplyStep(parser.ActionStep{Type: "ToggleState", Var: "$flag"}, "", 0)
	if !eff.NeedsReparse {
		t.Fatalf("expected NeedsReparse")
	}
	if v, _ := st.GetVar("$flag"); v != true {
		t.Fatalf("expected $flag=true, got %#v", v)
	}

	st.ApplyStep(parser.ActionStep{Type: "Increment", Var: "$count", Value: float64(3)}, "", 0)
	if v, _ := st.GetVar("$count"); v != float64(5) {
		t.Fatalf("expected $count=5, got %#v", v)
	}

	st.ApplyStep(parser.ActionStep{Type: "AppendItem", Var: "$items", Value: "b"}, "", 0)
	v, _ := st.GetVar("$items")
	if arr, ok := v.([]any); !ok || len(arr) != 2 || arr[1] != "b" {
		t.Fatalf("expected [a b], got %#v", v)
	}

	st.ApplyStep(parser.ActionStep{Type: "RemoveItem", Var: "$items", Value: "a"}, "", 0)
	v, _ = st.GetVar("$items")
	if arr, ok := v.([]any); !ok || len(arr) != 1 || arr[0] != "b" {
		t.Fatalf("expected [b], got %#v", v)
	}

	st.ApplyStep(parser.ActionStep{Type: "Reset", Vars: []string{"$count"}}, "", 0)
	if v, _ := st.GetVar("$count"); v != float64(0) {
		t.Fatalf("expected reset $count=0, got %#v", v)
	}

	st.ApplyStep(parser.ActionStep{
		Type:    "OpenModal",
		Message: "Solo Leveling",
		Context: map[string]any{"title": "Solo Leveling", "score": 8.9, "image": "https://example.com/p.jpg"},
	}, "", 4)
	if !st.Modal.Open || st.Modal.Title != "Solo Leveling" || st.Modal.ImageURL == "" {
		t.Fatalf("unexpected modal state: %#v", st.Modal)
	}
	prev := st.CloseModal()
	if prev != 4 || st.Modal.Open {
		t.Fatalf("expected modal closed and returnFocus=4, got open=%v prev=%d", st.Modal.Open, prev)
	}
}
