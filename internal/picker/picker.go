// Package picker is the interactive instance picker shared by the ssh and ssm
// commands: a filterable list on the left, the details of the highlighted
// entry on the right and an input line below.
package picker

import (
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/AndreZiviani/fzf-wrapper/v2"
	"github.com/charmbracelet/x/ansi"
)

// ErrAborted is returned by Pick when the user leaves without choosing.
var ErrAborted = errors.New("aborting by user request")

// Entry is one selectable item. Line is the text shown in the list, Details
// the text shown on the right while the entry is highlighted. Details is also
// the text the fuzzy matcher runs against.
type Entry struct {
	Line    string
	Details string
}

// Pick shows the picker and returns the index of the chosen entry, or
// ErrAborted.
func Pick(entries []Entry) (int, error) {
	final, err := tea.NewProgram(newModel(entries)).Run()
	if err != nil {
		if errors.Is(err, tea.ErrInterrupted) {
			return -1, ErrAborted
		}
		return -1, fmt.Errorf("running the instance picker: %w", err)
	}

	m := final.(Model)
	if m.chosen < 0 {
		return -1, ErrAborted
	}

	return m.chosen, nil
}

type pane int

const (
	paneInput pane = iota
	paneList
	paneDetails
)

// fzfInput adapts the entries to the matcher: it matches against Details.
type fzfInput []Entry

func (f fzfInput) FzfInputList() []string {
	out := make([]string, 0, len(f))
	for _, e := range f {
		out = append(out, e.Details)
	}
	return out
}

func (f fzfInput) FzfInputLen() int { return len(f) }

// row is one line of the list. Rows are stored top to bottom, which is the
// reverse of the ranking: the best match is the last row, next to the input.
type row struct {
	entry   int
	details string // highlighted details when a filter is active
}

// Model is the Bubble Tea model of the picker.
type Model struct {
	entries []Entry
	fz      *fzfwrapper.Wrapper
	input   textinput.Model

	rows []row
	cur  int // selected row
	off  int // first visible row
	hoff int // horizontal scroll of the list, in columns

	focus pane

	dOff int  // first visible line of the details pane
	dEnd bool // keep the details pane scrolled to its end

	w, h int

	chosen int // entry index, -1 until Enter
}

func newModel(entries []Entry) Model {
	in := textinput.New()
	in.Prompt = ">: "
	in.SetVirtualCursor(false)
	field := lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Background(lipgloss.Color("12"))
	state := textinput.StyleState{
		Text:        field,
		Placeholder: field,
		Suggestion:  field,
		Prompt:      lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Background(lipgloss.Color("0")),
	}
	in.SetStyles(textinput.Styles{
		Focused: state,
		Blurred: state,
		Cursor:  textinput.CursorStyle{Color: lipgloss.Color("15"), Shape: tea.CursorBlock},
	})
	in.Focus()

	fz := fzfwrapper.NewWrapper(fzfwrapper.WithSortBy(fzfwrapper.ByScore, fzfwrapper.ByPosition, fzfwrapper.ByLength))
	fz.SetInput(fzfInput(entries))

	m := Model{
		entries: entries,
		fz:      fz,
		input:   in,
		chosen:  -1,
	}
	m.refilter()

	return m
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd { return nil }

// refilter rebuilds the rows from the input text. The selection goes to the
// best match, which is the bottom row.
func (m *Model) refilter() {
	text := m.input.Value()

	if text == "" {
		m.rows = make([]row, 0, len(m.entries))
		for i := len(m.entries) - 1; i >= 0; i-- {
			m.rows = append(m.rows, row{entry: i, details: m.entries[i].Details})
		}
	} else {
		m.fz.SetPattern(text)
		results, _ := m.fz.Fuzzy()

		m.rows = make([]row, 0, len(results))
		for i := len(results) - 1; i >= 0; i-- {
			m.rows = append(m.rows, row{
				entry:   int(results[i].Item.Index()),
				details: results[i].HighlightResult(),
			})
		}
		m.off = 0
	}

	m.cur = max(len(m.rows)-1, 0)
}

// geometry returns the outer sizes of the list pane and details pane, and
// their shared height. The input line takes the last row, the two panes split
// the width, the left one getting the rounded-down half.
func (m Model) geometry() (listW, detailsW, paneH int) {
	listW = m.w / 2
	return listW, m.w - listW, max(m.h-1, 0)
}

func inner(n int) int { return max(n-2, 0) }

// detailLines returns the wrapped lines of the details pane.
func (m Model) detailLines() []string {
	if len(m.rows) == 0 {
		return nil
	}

	_, w, _ := m.geometry()

	// The details pane always shows the text plus one trailing newline.
	text := strings.TrimSuffix(m.rows[m.cur].details+"\n", "\n")

	return wrapLines(strings.Split(text, "\n"), inner(w))
}

// settle brings the scroll state back into range after any change.
func (m *Model) settle() {
	listW, _, paneH := m.geometry()
	ih := inner(paneH)

	// details pane
	n := len(m.detailLines())
	if m.dEnd || m.dOff > n-ih {
		m.dOff = n - ih
	}
	m.dOff = max(m.dOff, 0)

	// list: keep the selection visible
	if ih > 0 {
		if m.cur < m.off {
			m.off = m.cur
		} else if m.cur-m.off >= ih {
			m.off = m.cur + 1 - ih
		}
	}

	// list: do not scroll right past the longest visible line
	m.hoff = max(m.hoff, 0)
	if m.hoff > 0 {
		iw := inner(listW)
		widest := 0
		for i := m.off; i < len(m.rows) && i < m.off+ih; i++ {
			widest = max(widest, ansi.StringWidth(m.entries[m.rows[i].entry].Line)-m.hoff)
		}
		if widest < iw {
			m.hoff = max(m.hoff-(iw-widest), 0)
		}
	}
}

func (m *Model) setFocus(p pane) {
	m.focus = p
	if p == paneInput {
		m.input.Focus()
	} else {
		m.input.Blur()
	}
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.input.SetWidth(max(m.w-lipgloss.Width(m.input.Prompt)-1, 1))
	case tea.KeyPressMsg:
		m, cmd = m.key(msg)
	case tea.PasteMsg:
		if m.focus == paneInput {
			m = m.editInput(msg)
		}
	case tea.MouseClickMsg:
		m.click(msg.Mouse())
	case tea.MouseWheelMsg:
		m.wheel(msg.Mouse())
	}

	m.settle()

	return m, cmd
}

// editInput forwards a message to the input and refilters when the text
// changed.
func (m Model) editInput(msg tea.Msg) Model {
	before := m.input.Value()
	m.input, _ = m.input.Update(msg)
	if m.input.Value() != before {
		m.refilter()
	}

	return m
}

func (m Model) key(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	k := msg.String()

	switch k {
	case "ctrl+c":
		return m, tea.Quit
	case "enter":
		// With no rows there is nothing to choose.
		if len(m.rows) == 0 {
			return m, nil
		}
		m.chosen = m.rows[m.cur].entry
		return m, tea.Quit
	case "tab":
		m.setFocus((m.focus + 1) % 3)
		return m, nil
	case "shift+tab":
		m.setFocus((m.focus + 2) % 3)
		return m, nil
	case "up", "down":
		if m.focus != paneDetails {
			m.moveSelection(k == "down")
			return m, nil
		}
	}

	switch m.focus {
	case paneInput:
		m = m.editInput(msg)
	case paneList:
		m.listKey(k)
	case paneDetails:
		m.detailsKey(k)
	}

	return m, nil
}

// moveSelection moves the selection one row, wrapping around at both ends.
func (m *Model) moveSelection(down bool) {
	n := len(m.rows)
	if n == 0 {
		return
	}

	if down {
		m.cur = (m.cur + 1) % n
	} else {
		m.cur = (m.cur - 1 + n) % n
	}
}

func (m *Model) listKey(k string) {
	n := len(m.rows)
	if n == 0 {
		return
	}

	_, _, paneH := m.geometry()
	ih := inner(paneH)

	switch k {
	case "right":
		m.hoff += 2
	case "left":
		m.hoff -= 2
	case "home":
		m.cur = 0
	case "end":
		m.cur = n - 1
	case "pgdown":
		m.cur = min(m.cur+ih, n-1)
	case "pgup":
		m.cur = max(m.cur-ih, 0)
	}
}

func (m *Model) detailsKey(k string) {
	_, _, paneH := m.geometry()
	ih := inner(paneH)

	switch k {
	case "g", "home":
		m.dEnd = false
		m.dOff = 0
	case "G", "end":
		m.dEnd = true
	case "j", "down":
		m.dOff++
	case "k", "up":
		m.dEnd = false
		m.dOff--
	case "pgdown", "ctrl+f":
		m.dOff += ih
	case "pgup", "ctrl+b":
		m.dEnd = false
		m.dOff -= ih
	}
}

// at reports which pane a screen position falls in.
func (m Model) at(x, y int) (pane, bool) {
	listW, _, paneH := m.geometry()

	switch {
	case y == m.h-1 && m.h > 0:
		return paneInput, true
	case y < 0 || y >= paneH:
		return 0, false
	case x < listW:
		return paneList, true
	default:
		return paneDetails, true
	}
}

func (m *Model) click(ms tea.Mouse) {
	if ms.Button != tea.MouseLeft {
		return
	}

	p, ok := m.at(ms.X, ms.Y)
	if !ok {
		return
	}

	m.setFocus(p)

	if p == paneList {
		// Row 0 of the pane is the border.
		if i := ms.Y - 1 + m.off; ms.Y >= 1 && ms.Y-1 < inner(m.h-1) && i < len(m.rows) {
			m.cur = i
		}
	}
}

func (m *Model) wheel(ms tea.Mouse) {
	p, ok := m.at(ms.X, ms.Y)
	if !ok {
		return
	}

	_, _, paneH := m.geometry()
	ih := inner(paneH)

	switch p {
	case paneList:
		switch ms.Button {
		case tea.MouseWheelUp:
			m.off = max(m.off-1, 0)
		case tea.MouseWheelDown:
			if len(m.rows)-m.off > ih {
				m.off++
			}
		case tea.MouseWheelLeft:
			m.hoff--
		case tea.MouseWheelRight:
			m.hoff++
		}
	case paneDetails:
		switch ms.Button {
		case tea.MouseWheelUp:
			m.dEnd = false
			m.dOff--
		case tea.MouseWheelDown:
			m.dOff++
		}
	}
}
