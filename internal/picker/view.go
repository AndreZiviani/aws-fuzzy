package picker

import (
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Base styles of each region, as SGR sequences. Every one starts with a reset
// so it can be re-applied after the reset a highlighted text carries.
const (
	reset = "\x1b[0m"

	styleBorder   = "\x1b[0;97;40m"               // white on black
	styleText     = "\x1b[0;97;40m"               // white on black
	styleListItem = "\x1b[0;38;2;169;169;169;40m" // dark gray on black
	styleSelected = "\x1b[0;1;97;48;2;47;79;79m"  // bold white on dark slate gray
	stylePadding  = "\x1b[0;97;40m"               // white on black
)

var sgrRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// wrapLines word-wraps each line to width. A style opened on one line and
// still open at its end is opened again on the next line.
func wrapLines(lines []string, width int) []string {
	if width <= 0 {
		return nil
	}

	var out []string
	active := ""

	for _, l := range lines {
		for _, w := range strings.Split(ansi.Wrap(l, width, ""), "\n") {
			out = append(out, active+w)

			for _, seq := range sgrRe.FindAllString(w, -1) {
				if seq == "\x1b[m" || seq == reset {
					active = ""
				} else {
					active += seq
				}
			}
		}
	}

	return out
}

// paint fits s to exactly w columns and paints it with base, keeping base in
// force after any reset inside s.
func paint(s string, w int, base string) string {
	s = ansi.Truncate(s, w, "")
	pad := w - ansi.StringWidth(s)

	s = strings.ReplaceAll(s, "\x1b[m", reset)
	s = strings.ReplaceAll(s, reset, reset+base)

	return base + s + base + strings.Repeat(" ", max(pad, 0)) + reset
}

// box draws content inside a border, w by h cells. A focused pane gets the
// double-line border.
func box(content []string, w, h int, focused bool) []string {
	if w < 2 || h < 2 {
		blank := paint("", w, stylePadding)
		out := make([]string, h)
		for i := range out {
			out[i] = blank
		}
		return out
	}

	b := lipgloss.NormalBorder()
	if focused {
		b = lipgloss.DoubleBorder()
	}

	out := make([]string, 0, h)
	out = append(out, paint(b.TopLeft+strings.Repeat(b.Top, w-2)+b.TopRight, w, styleBorder))

	for i := 0; i < h-2; i++ {
		line := ""
		if i < len(content) {
			line = content[i]
		}
		out = append(out, paint(b.Left, 1, styleBorder)+line+paint(b.Right, 1, styleBorder))
	}

	return append(out, paint(b.BottomLeft+strings.Repeat(b.Bottom, w-2)+b.BottomRight, w, styleBorder))
}

func (m Model) listContent(w, h int) []string {
	lines := make([]string, 0, h)

	for i := m.off; i < len(m.rows) && len(lines) < h; i++ {
		text := m.entries[m.rows[i].entry].Line
		text = ansi.Truncate(ansi.TruncateLeft(text, m.hoff, ""), w, "")

		if i == m.cur {
			lines = append(lines, paint(text, w, styleSelected))
		} else {
			lines = append(lines, paint(text, w, styleListItem))
		}
	}

	for len(lines) < h {
		lines = append(lines, paint("", w, stylePadding))
	}

	return lines
}

func (m Model) detailsContent(w, h int) []string {
	all := m.detailLines()
	lines := make([]string, 0, h)

	for i := m.dOff; i < len(all) && len(lines) < h; i++ {
		lines = append(lines, paint(all[i], w, styleText))
	}

	for len(lines) < h {
		lines = append(lines, paint("", w, stylePadding))
	}

	return lines
}

// View implements tea.Model.
func (m Model) View() tea.View {
	var v tea.View

	if m.w <= 0 || m.h <= 0 {
		return v
	}

	listW, detailsW, paneH := m.geometry()

	left := box(m.listContent(inner(listW), inner(paneH)), listW, paneH, m.focus == paneList)
	right := box(m.detailsContent(inner(detailsW), inner(paneH)), detailsW, paneH, m.focus == paneDetails)

	rows := make([]string, 0, m.h)
	for i := range left {
		rows = append(rows, left[i]+right[i])
	}
	rows = append(rows, paint(m.input.View(), m.w, stylePadding))

	v.SetContent(strings.Join(rows, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion

	if m.focus == paneInput {
		if c := m.input.Cursor(); c != nil {
			c.Y = m.h - 1
			v.Cursor = c
		}
	}

	return v
}
