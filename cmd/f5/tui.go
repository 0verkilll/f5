// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type uiState int

const (
	stateMenu uiState = iota
	stateForm
	stateResult
)

type opKind int

const (
	kindDetect opKind = iota
	kindEmbed
	kindExtract
	kindEncode
)

var menuItems = []struct {
	name string
	desc string
	kind opKind
}{
	{"Detect", "Statistically test a JPEG for an F5 payload", kindDetect},
	{"Embed", "Hide a message inside a cover JPEG", kindEmbed},
	{"Extract", "Recover a hidden message from a stego JPEG", kindExtract},
	{"Encode", "Encode an image to an f5.jar-compatible JPEG", kindEncode},
}

var (
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("213"))
	cursorStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("213"))
	descStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	labelStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	focusStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("213"))
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("42")).Bold(true)
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true)
	hintStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
)

// field is one labelled text input within a form.
type field struct {
	label string
	input textinput.Model
}

type model struct {
	result   string
	fields   []field
	state    uiState
	cursor   int
	op       opKind
	focus    int
	resultOK bool
}

func newModel() model {
	return model{state: stateMenu}
}

func (m model) Init() tea.Cmd { return nil }

// buildFields returns the input fields for an operation.
func buildFields(kind opKind) []field {
	mk := func(label, placeholder string) field {
		ti := textinput.New()
		ti.Placeholder = placeholder
		ti.Prompt = ""
		return field{label: label, input: ti}
	}
	switch kind {
	case kindDetect:
		return []field{
			mk("Input JPEG", "path/to/image.jpg"),
			mk("Threshold", "blank = library default"),
		}
	case kindEmbed:
		return []field{
			mk("Cover JPEG", "path/to/cover.jpg"),
			mk("Password", "secret passphrase"),
			mk("Message", "text to hide"),
			mk("Output JPEG", "path/to/stego.jpg"),
		}
	case kindExtract:
		return []field{
			mk("Stego JPEG", "path/to/stego.jpg"),
			mk("Password", "secret passphrase"),
			mk("Output file", "blank = show inline"),
		}
	case kindEncode:
		return []field{
			mk("Input image", "path/to/image.png"),
			mk("Quality", "1-100 (default 80)"),
			mk("Output JPEG", "path/to/out.jpg"),
		}
	default:
		return nil
	}
}

func (m *model) enterForm(kind opKind) {
	m.op = kind
	m.fields = buildFields(kind)
	m.focus = 0
	m.state = stateForm
	if len(m.fields) > 0 {
		m.fields[0].input.Focus()
	}
}

func (m *model) setFocus(i int) {
	if len(m.fields) == 0 {
		return
	}
	if i < 0 {
		i = len(m.fields) - 1
	}
	i %= len(m.fields)
	for j := range m.fields {
		if j == i {
			m.fields[j].input.Focus()
		} else {
			m.fields[j].input.Blur()
		}
	}
	m.focus = i
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m.updateInputs(msg)
	}
	if key.Type == tea.KeyCtrlC {
		return m, tea.Quit
	}
	switch m.state {
	case stateMenu:
		return m.updateMenu(key)
	case stateForm:
		return m.updateForm(key)
	case stateResult:
		// Any of these keys returns to the menu.
		switch key.String() {
		case "esc", "enter", "q":
			m.state = stateMenu
		}
		return m, nil
	}
	return m, nil
}

func (m model) updateMenu(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "q":
		return m, tea.Quit
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(menuItems)-1 {
			m.cursor++
		}
	case "enter":
		m.enterForm(menuItems[m.cursor].kind)
	}
	return m, nil
}

func (m model) updateForm(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		m.state = stateMenu
		return m, nil
	case "tab", "down":
		m.setFocus(m.focus + 1)
		return m, nil
	case "shift+tab", "up":
		m.setFocus(m.focus - 1)
		return m, nil
	case "enter":
		m.runOp()
		return m, nil
	}
	return m.updateInputs(key)
}

func (m model) updateInputs(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.state != stateForm {
		return m, nil
	}
	var cmds []tea.Cmd
	for i := range m.fields {
		var cmd tea.Cmd
		m.fields[i].input, cmd = m.fields[i].input.Update(msg)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

func (m *model) val(i int) string { return strings.TrimSpace(m.fields[i].input.Value()) }

// runOp executes the current form's operation and moves to the result screen.
func (m *model) runOp() {
	var text string
	var err error
	switch m.op {
	case kindDetect:
		text, err = m.runDetect()
	case kindEmbed:
		text, err = m.runEmbed()
	case kindExtract:
		text, err = m.runExtract()
	case kindEncode:
		text, err = m.runEncode()
	}
	if err != nil {
		m.result = err.Error()
		m.resultOK = false
	} else {
		m.result = text
		m.resultOK = true
	}
	m.state = stateResult
}

func (m *model) runDetect() (string, error) {
	data, err := os.ReadFile(m.val(0)) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return "", err
	}
	var threshold float64
	if t := m.val(1); t != "" {
		if threshold, err = strconv.ParseFloat(t, 64); err != nil {
			return "", fmt.Errorf("invalid threshold: %w", err)
		}
	}
	res, err := opDetect(data, threshold)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("verdict:    %s\ndetected:   %v\nbeta:       %.4f\nquality:    %d\nconfidence: %.3f",
		res.Verdict, res.Detected, res.Beta, res.Quality, res.Confidence), nil
}

func (m *model) runEmbed() (string, error) {
	if m.val(1) == "" || m.val(3) == "" {
		return "", fmt.Errorf("password and output path are required")
	}
	cover, err := os.ReadFile(m.val(0)) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return "", err
	}
	res, err := opEmbed(cover, m.val(1), []byte(m.val(2)))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(m.val(3), res.Output, 0o600); err != nil { //nolint:gosec // user-named output path is written by design (CLI/TUI)
		return "", err
	}
	return fmt.Sprintf("embedded %d bytes at k=%d (%d shrinkage events)\nwrote %s",
		res.BytesEmbedded, res.KParameter, res.ShrinkageCount, m.val(3)), nil
}

func (m *model) runExtract() (string, error) {
	if m.val(1) == "" {
		return "", fmt.Errorf("password is required")
	}
	data, err := os.ReadFile(m.val(0)) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return "", err
	}
	msg, err := opExtract(data, m.val(1))
	if err != nil {
		return "", err
	}
	if out := m.val(2); out != "" {
		if err := os.WriteFile(out, msg, 0o600); err != nil { //nolint:gosec // user-named output path is written by design (CLI/TUI)
			return "", err
		}
		return fmt.Sprintf("recovered %d bytes\nwrote %s", len(msg), out), nil
	}
	if !printable(msg) {
		return fmt.Sprintf("recovered %d bytes (binary; set an output file to save)", len(msg)), nil
	}
	return fmt.Sprintf("recovered %d bytes:\n\n%s", len(msg), msg), nil
}

func (m *model) runEncode() (string, error) {
	if m.val(2) == "" {
		return "", fmt.Errorf("output path is required")
	}
	quality := 80
	if q := m.val(1); q != "" {
		var err error
		if quality, err = strconv.Atoi(q); err != nil {
			return "", fmt.Errorf("invalid quality: %w", err)
		}
	}
	data, err := os.ReadFile(m.val(0)) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return "", err
	}
	res, err := opEncode(data, quality)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(m.val(2), res.Output, 0o600); err != nil { //nolint:gosec // user-named output path is written by design (CLI/TUI)
		return "", err
	}
	return fmt.Sprintf("encoded %dx%d image to %d bytes\nwrote %s",
		res.Width, res.Height, len(res.Output), m.val(2)), nil
}

func printable(b []byte) bool {
	for _, r := range string(b) {
		if !unicode.IsPrint(r) && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

func (m model) View() string {
	switch m.state {
	case stateForm:
		return m.viewForm()
	case stateResult:
		return m.viewResult()
	default:
		return m.viewMenu()
	}
}

func (m model) viewMenu() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("f5 — F5 JPEG steganography toolkit") + "\n\n")
	for i, it := range menuItems {
		cursor := "  "
		name := labelStyle.Render(it.name)
		if i == m.cursor {
			cursor = cursorStyle.Render("> ")
			name = focusStyle.Render(it.name)
		}
		fmt.Fprintf(&b, "%s%s  %s\n", cursor, name, descStyle.Render(it.desc))
	}
	b.WriteString("\n" + hintStyle.Render("↑/↓ move · enter select · q quit"))
	return b.String()
}

func (m model) viewForm() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(menuItems[m.op].name) + "\n\n")
	for i := range m.fields {
		f := &m.fields[i]
		label := labelStyle.Render(fmt.Sprintf("%-12s", f.label))
		if i == m.focus {
			label = focusStyle.Render(fmt.Sprintf("%-12s", f.label))
		}
		fmt.Fprintf(&b, "%s %s\n", label, f.input.View())
	}
	b.WriteString("\n" + hintStyle.Render("tab move · enter run · esc back · ctrl+c quit"))
	return b.String()
}

func (m model) viewResult() string {
	var b strings.Builder
	if m.resultOK {
		b.WriteString(okStyle.Render("✓ done") + "\n\n")
	} else {
		b.WriteString(errStyle.Render("✗ error") + "\n\n")
	}
	b.WriteString(m.result + "\n\n")
	b.WriteString(hintStyle.Render("enter/esc menu · ctrl+c quit"))
	return b.String()
}
