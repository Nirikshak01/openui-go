package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/openui-hackathon/openui-go/pkg/parser"
)

func TestDemoModelInteractiveFlows(t *testing.T) {
	m := newModel(true, false, false, "", "", "")
	m.Update(tea.WindowSizeMsg{Width: 112, Height: 42})
	dash := buildDemoDashboard()
	m.streaming = false
	m.streamParser = parser.NewStreamParser()
	m.streamParser.Push(dash)
	m.streamParser.Finish()
	m.rerender()

	view := m.View()
	plain := ansi.Strip(view)
	for _, want := range []string{"openui-go", "System, RAM, Storage & Diagnostics", "System RAM", "Root Storage", "RAM & Storage"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("expected demo view to contain %q", want)
		}
	}

	// Switch to System Diagnostics tab and activate "Inspect" -> opens modal overlay
	for i, f := range m.renderOut.Focusables {
		if f.Kind == "tab" && f.TabValue == "diag" {
			m.focusIdx = i
			m.activateFocused()
			break
		}
	}
	foundInspect := false
	for i, f := range m.renderOut.Focusables {
		if f.Kind == "button" && f.Label == "Inspect" {
			m.focusIdx = i
			foundInspect = true
			break
		}
	}
	if !foundInspect {
		t.Fatalf("expected Inspect button in System Diagnostics tab focusables")
	}
	m.activateFocused()
	if m.mode != modeModal || !m.stateStore.Modal.Open {
		t.Fatalf("expected modal overlay to open on Inspect activation")
	}
	modalPlain := ansi.Strip(m.View())
	if !strings.Contains(modalPlain, "Close [Esc]") {
		t.Fatalf("expected Close button in modal overlay")
	}

	// Esc closes modal and restores modeNormal
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != modeNormal || m.stateStore.Modal.Open {
		t.Fatalf("expected Esc to close modal")
	}

	// Switch back to RAM & Storage tab and filter for "Disk" via input
	for i, f := range m.renderOut.Focusables {
		if f.Kind == "tab" && f.TabValue == "storage" {
			m.focusIdx = i
			m.activateFocused()
			break
		}
	}
	for _, f := range m.renderOut.Focusables {
		if f.Kind == "input" && f.Name == "filter" {
			m.setFieldValue(f, "Disk")
			break
		}
	}
	afterFilter := ansi.Strip(m.View())
	if !strings.Contains(afterFilter, "Disk /") || strings.Contains(afterFilter, "Page Cache") {
		t.Fatalf("expected filter 'Disk' to show Disk mounts and hide Page Cache")
	}

	// Verify OpenInspectModal OpenURL produces Open Page + Copy Link modal buttons
	m.stateStore.OpenInspectModal("Frieren", map[string]any{
		"title": "Frieren",
		"url":   "https://myanimelist.net/anime/52991",
		"image": "https://cdn.example.com/frieren.jpg",
	}, 0)
	m.openModalOverlay()
	modalView := ansi.Strip(m.View())
	for _, want := range []string{"Close [Esc]", "Open Page", "Copy Link", "Copy Image URL"} {
		if !strings.Contains(modalView, want) {
			t.Fatalf("expected modal to contain %q, got:\n%s", want, modalView)
		}
	}
}
