// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func asModel(t *testing.T, m tea.Model) model {
	t.Helper()
	mm, ok := m.(model)
	if !ok {
		t.Fatalf("expected model, got %T", m)
	}
	return mm
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func TestBuildFieldsPerOperation(t *testing.T) {
	cases := map[opKind]int{kindDetect: 2, kindEmbed: 4, kindExtract: 3, kindEncode: 3}
	for kind, want := range cases {
		if got := len(buildFields(kind)); got != want {
			t.Fatalf("buildFields(%d) = %d fields, want %d", kind, got, want)
		}
	}
}

func TestMenuNavigationAndEnterForm(t *testing.T) {
	var m tea.Model = newModel()
	// Move down to "Embed" (index 1) and enter its form.
	m, _ = m.Update(key("down"))
	m, _ = m.Update(key("enter"))
	got := asModel(t, m)
	if got.state != stateForm {
		t.Fatalf("state = %v, want stateForm", got.state)
	}
	if got.op != kindEmbed {
		t.Fatalf("op = %v, want kindEmbed", got.op)
	}
	if len(got.fields) != 4 {
		t.Fatalf("embed form has %d fields, want 4", len(got.fields))
	}
}

func TestFormEscReturnsToMenu(t *testing.T) {
	var m tea.Model = newModel()
	m, _ = m.Update(key("enter")) // open Detect form
	m, _ = m.Update(key("esc"))   // back to menu
	if asModel(t, m).state != stateMenu {
		t.Fatalf("state = %v, want stateMenu", asModel(t, m).state)
	}
}

func TestMenuCursorClamps(t *testing.T) {
	var m tea.Model = newModel()
	// Pressing up at the top must not move the cursor below zero.
	m, _ = m.Update(key("up"))
	if c := asModel(t, m).cursor; c != 0 {
		t.Fatalf("cursor = %d, want 0", c)
	}
	// Pressing down past the end must clamp at the last item.
	for i := 0; i < len(menuItems)+3; i++ {
		m, _ = m.Update(key("down"))
	}
	if c := asModel(t, m).cursor; c != len(menuItems)-1 {
		t.Fatalf("cursor = %d, want %d", c, len(menuItems)-1)
	}
}

func TestViewsRender(t *testing.T) {
	m := newModel()
	if m.View() == "" {
		t.Fatal("menu view empty")
	}
	m.enterForm(kindEmbed)
	if m.View() == "" {
		t.Fatal("form view empty")
	}
	m.state = stateResult
	m.result = "done"
	m.resultOK = true
	if m.View() == "" {
		t.Fatal("result view empty")
	}
}
