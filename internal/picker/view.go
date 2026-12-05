package picker

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Only the terminal palette and text attributes are used, so the picker
// follows the theme of the terminal. Nothing sets a background.
const (
	attrBold      = "1"
	attrDim       = "2"
	attrUnderline = "4"
	attrReverse   = "7"
	colorRed      = "31"

	reset = "\x1b[0m"

	ellipsis = "…"

	// wideWidth is the narrowest terminal that puts the details beside the
	// table.
	wideWidth = 100
	// stackedHeight is the least height of the list area that leaves room
	// for the table and a details pane under it.
	stackedHeight = 16
	// sideHeight is the least height of the list area worth splitting.
	sideHeight = 6

	maxHintWidth = 28
)

var sgrRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// sty wraps text in the given SGR codes.
func sty(text string, codes ...string) string {
	if len(codes) == 0 || text == "" {
		return text
	}

	return "\x1b[" + strings.Join(codes, ";") + "m" + text + reset
}

func (m Model) matchCodes() []string {
	if m.color {
		return []string{attrBold, attrUnderline, colorRed}
	}

	return []string{attrBold, attrUnderline}
}

// merge appends the codes of extra that base does not have yet.
func merge(base, extra []string) []string {
	out := append([]string(nil), base...)

	for _, e := range extra {
		dup := false
		for _, b := range base {
			dup = dup || b == e
		}
		if !dup {
			out = append(out, e)
		}
	}

	return out
}

// mark styles the runes of text listed in local with the match style, on top
// of the base codes.
func (m Model) mark(text string, local []int, base []string) string {
	if len(local) == 0 {
		return sty(text, base...)
	}

	hit := map[int]bool{}
	for _, p := range local {
		hit[p] = true
	}

	runes := []rune(text)

	var b strings.Builder

	for i := 0; i < len(runes); {
		j := i
		for j < len(runes) && hit[j] == hit[i] {
			j++
		}

		codes := base
		if hit[i] {
			codes = merge(base, m.matchCodes())
		}
		b.WriteString(sty(string(runes[i:j]), codes...))
		i = j
	}

	return b.String()
}

// wrapLines word-wraps each line to width. A style opened on one line and
// still open at its end is opened again on the next line. Only spaces are
// break points, so an identifier is cut only when it is longer than the
// width.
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

// fit cuts s to w columns, with an ellipsis when it is cut, and pads it with
// spaces to exactly w. Padding takes the base codes so a reversed row stays
// reversed to its end.
func fit(s string, w int, base ...string) string {
	if w <= 0 {
		return ""
	}

	s = ansi.Truncate(s, w, ellipsis)

	return s + sty(strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)), base...)
}

// layout is where everything goes on the screen.
type layout struct {
	listW, listH int

	det                    bool
	detX, detY, detW, detH int

	filterY int
	footer  bool
}

func (m Model) layout() layout {
	var l layout

	l.footer = m.h >= 5
	l.filterY = max(m.h-1, 0)
	if l.footer {
		l.filterY = m.h - 2
	}

	area := l.filterY
	l.listW, l.listH = m.w, area

	switch {
	case m.w >= wideWidth && area >= sideHeight:
		l.det = true
		l.detW = max(40, m.w*2/5)
		l.detH = area
		l.listW = m.w - l.detW
		l.detX = l.listW
	case m.w < wideWidth && area >= stackedHeight:
		l.det = true
		l.detH = max(8, area*2/5)
		l.detW = m.w
		l.listH = area - l.detH
		l.detY = l.listH
	}

	return l
}

// visible is the number of table rows the list area can show.
func (m Model) visible() int {
	l := m.layout()
	if l.listH >= 2 {
		return l.listH - 1
	}

	return l.listH
}

// rowAt returns the row drawn at a screen position.
func (m Model) rowAt(x, y int) (int, bool) {
	l := m.layout()
	if x < 0 || x >= l.listW || y < 0 || y >= l.listH || l.listH < 2 {
		return 0, false
	}

	shown := min(m.visible(), len(m.rows)-m.off)
	top := l.listH - shown

	if y < top {
		return 0, false
	}

	return m.off + y - top, true
}

func (m Model) statusWidth() int {
	return 2*len(fmt.Sprint(len(m.items))) + 1
}

// colLayout is the width given to one visible column.
type colLayout struct {
	idx, w int
}

func (m Model) tableWidth(cols []colLayout) int {
	w := 0
	for _, c := range cols {
		w += c.w + 2
	}

	return max(w-2, 0)
}

// requiredWidth is the room the required columns need at their natural width.
func (m Model) requiredWidth() int {
	var cols []colLayout
	for i, c := range m.cols {
		if c.Required {
			cols = append(cols, colLayout{i, m.natW[i]})
		}
	}

	return m.tableWidth(cols)
}

// fitColumns picks the columns that fit in avail, dropping from the right but
// never below the last required one. When even those do not fit, the first
// column gives up width.
func (m Model) fitColumns(avail int) []colLayout {
	need := 1
	for i, c := range m.cols {
		if c.Required {
			need = i + 1
		}
	}
	need = min(need, len(m.cols))

	var cols []colLayout

	for k := len(m.cols); k >= need; k-- {
		cols = cols[:0]
		for i := 0; i < k; i++ {
			cols = append(cols, colLayout{i, m.natW[i]})
		}
		if m.tableWidth(cols) <= avail {
			return cols
		}
	}

	if over := m.tableWidth(cols) - avail; len(cols) > 0 && over > 0 {
		cols[0].w = max(cols[0].w-over, min(cols[0].w, 6))
	}

	return cols
}

// hintsOf lists, for a row, the names of the matched pieces the visible
// columns do not show.
func (m Model) hintsOf(r row, shown int) []string {
	if len(r.hits) == 0 {
		return nil
	}

	ix := m.ix[r.item]

	order := make([]int, 0, len(r.hits))
	for s := range r.hits {
		order = append(order, s)
	}
	sort.Ints(order)

	var out []string

	for _, s := range order {
		sg := ix.segs[s]

		switch {
		case sg.cell >= 0 && sg.cell < shown:
			// visible in the table, highlighted there
		case sg.cell >= 0:
			out = append(out, strings.ToLower(ix.cellTitle[sg.cell])+" "+clean(m.items[r.item].Cells[sg.cell]))
		default:
			out = append(out, sg.hint)
		}
	}

	return out
}

func joinHints(h []string) string {
	switch len(h) {
	case 0:
		return ""
	case 1:
		return h[0]
	}

	return fmt.Sprintf("%s +%d", h[0], len(h)-1)
}

// columns decides which columns the table shows and how much room is left
// for the match hint. A hint is only worth showing when it fits, so while a
// filter matches things the table does not show, room is held back for it,
// which can drop one more column.
func (m Model) columns(listW int) ([]colLayout, int) {
	avail := listW - 2
	reserve := 0

	var cols []colLayout

	for range len(m.cols) + 1 {
		cols = m.fitColumns(avail - reserve)

		widest := 0
		for _, r := range m.rows {
			widest = max(widest, ansi.StringWidth(joinHints(m.hintsOf(r, len(cols)))))
		}

		want := 0
		if widest > 0 {
			want = min(widest, maxHintWidth) + 2
		}
		if want <= reserve {
			break
		}

		// never hold back so much that a required column no longer fits
		want = min(want, max(avail-m.requiredWidth(), 0))
		if want <= reserve {
			break
		}
		reserve = want
	}

	return cols, max(avail-m.tableWidth(cols)-2, 0)
}

func (m Model) headerLine(cols []colLayout, w int) string {
	parts := []string{"  "}
	for i, c := range cols {
		if i > 0 {
			parts = append(parts, "  ")
		}
		parts = append(parts, fit(m.cols[c.idx].Title, c.w))
	}

	return sty(fit(strings.Join(parts, ""), w), attrDim)
}

func (m Model) rowLine(r row, selected bool, cols []colLayout, hintW, w int) string {
	var base []string
	marker := "  "
	if selected {
		base = []string{attrReverse, attrBold}
		marker = "› "
	}

	ix := m.ix[r.item]
	it := m.items[r.item]

	var b strings.Builder
	b.WriteString(sty(marker, base...))

	for i, c := range cols {
		if i > 0 {
			b.WriteString(sty("  ", base...))
		}

		cell := ""
		if c.idx < len(it.Cells) {
			cell = clean(it.Cells[c.idx])
		}

		var local []int
		if s := ix.cellSeg[c.idx]; s >= 0 {
			local = r.hits[s]
		}

		b.WriteString(fit(m.mark(cell, local, base), c.w, base...))
	}

	if hint := joinHints(m.hintsOf(r, len(cols))); hint != "" && hintW >= 6 {
		hb := append([]string{attrDim}, base...)
		b.WriteString(sty("  ", base...))
		b.WriteString(fit(sty(hint, hb...), hintW, base...))
	}

	return fit(b.String(), w, base...)
}

// listLines draws the list area: the table bottom-aligned, so the best match
// sits next to the filter line.
func (m Model) listLines(l layout) []string {
	if l.listH <= 0 {
		return nil
	}

	cols, hintW := m.columns(l.listW)

	var body []string

	if len(m.rows) == 0 {
		body = append(body, sty("  no matches", attrDim))
	}

	vis := m.visible()
	for i := m.off; i < len(m.rows) && i < m.off+vis; i++ {
		body = append(body, m.rowLine(m.rows[i], i == m.cur, cols, hintW, l.listW))
	}

	lines := make([]string, 0, l.listH)

	space := l.listH
	if l.listH >= 2 {
		space--
	}
	for i := 0; i < space-len(body); i++ {
		lines = append(lines, "")
	}
	if l.listH >= 2 {
		lines = append(lines, m.headerLine(cols, l.listW))
	}

	lines = append(lines, body...)
	if len(lines) > l.listH {
		lines = lines[len(lines)-l.listH:]
	}

	return lines
}

// detailLines builds the wrapped lines of the details pane for the selected
// row, in groups of aligned key and value pairs.
func (m Model) detailLines(width int) []string {
	if len(m.rows) == 0 || width <= 0 {
		return nil
	}

	r := m.rows[m.cur]
	it := m.items[r.item]
	ix := m.ix[r.item]

	keyW := 0
	for _, g := range it.Groups {
		for _, f := range g.Fields {
			keyW = max(keyW, ansi.StringWidth(clean(f.Key)))
		}
	}
	keyW = min(keyW, 18)

	valW := max(width-keyW-2, 1)
	indent := strings.Repeat(" ", keyW+2)

	var out []string

	for g, grp := range it.Groups {
		if len(grp.Fields) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, sty(grp.Name, attrBold))

		for f, fl := range grp.Fields {
			var local []int
			seg := -1

			if fl.Col != "" {
				for c, col := range m.cols {
					if col.Title == fl.Col {
						seg = ix.cellSeg[c]
					}
				}
			} else if s, ok := ix.fieldSeg[[2]int{g, f}]; ok {
				seg = s
			}
			if seg >= 0 {
				local = r.hits[seg]
			}

			key, val := clean(fl.Key), clean(fl.Value)
			var keyHits, valHits []int

			if seg >= 0 && ix.segs[seg].keyValue {
				kl := ix.segs[seg].keyLen
				for _, p := range local {
					switch {
					case p < kl:
						keyHits = append(keyHits, p)
					case p > kl:
						valHits = append(valHits, p-kl-1)
					}
				}
			} else {
				valHits = local
			}

			keyText := fit(m.mark(key, keyHits, []string{attrDim}), keyW)
			lines := wrapLines([]string{m.mark(val, valHits, nil)}, valW)
			if len(lines) == 0 {
				lines = []string{""}
			}

			for i, line := range lines {
				if i == 0 {
					out = append(out, keyText+"  "+line)
				} else {
					out = append(out, indent+line)
				}
			}
		}
	}

	return out
}

// box draws content inside a border with the title in the top edge.
func (m Model) box(title string, content []string, w, h int) []string {
	b := lipgloss.NormalBorder()
	edge := func(s string) string { return sty(s, attrDim) }

	if w < 2 || h < 2 {
		out := make([]string, h)
		for i := range out {
			out[i] = strings.Repeat(" ", max(w, 0))
		}
		return out
	}

	var head string
	if t := ansi.Truncate(clean(title), max(w-6, 0), ellipsis); t != "" {
		head = " " + sty(t, attrBold) + " "
	}
	fill := max(w-2-ansi.StringWidth(head), 0)

	out := make([]string, 0, h)
	out = append(out, edge(b.TopLeft+b.Top)+head+edge(strings.Repeat(b.Top, max(fill-1, 0))+b.TopRight))

	for i := 0; i < h-2; i++ {
		line := ""
		if i < len(content) {
			line = content[i]
		}
		out = append(out, edge(b.Left)+fit(line, w-2)+edge(b.Right))
	}

	return append(out, edge(b.BottomLeft+strings.Repeat(b.Bottom, w-2)+b.BottomRight))
}

func (m Model) detailBox(l layout) []string {
	title := ""
	if len(m.rows) > 0 {
		title = m.items[m.rows[m.cur].item].Title
	}

	lines := m.detailLines(l.detW - 2)

	inner := max(l.detH-2, 0)
	if m.dOff < len(lines) {
		lines = lines[m.dOff:]
	} else {
		lines = nil
	}
	if len(lines) > inner {
		lines = lines[:inner]
	}

	return m.box(title, lines, l.detW, l.detH)
}

// helpVariants are the footer texts, longest first.
func helpVariants(det bool) []string {
	if det {
		return []string{
			"↑/↓ select · PgUp/PgDn page · Shift+↑/↓ scroll details · Enter choose · Esc quit",
			"↑/↓ select · Shift+↑/↓ details · Enter choose · Esc quit",
			"↑/↓ select · Enter choose · Esc quit",
			"Enter choose · Esc quit",
		}
	}

	return []string{
		"↑/↓ select · PgUp/PgDn page · Enter choose · Esc quit",
		"↑/↓ select · Enter choose · Esc quit",
		"Enter choose · Esc quit",
	}
}

func footerLine(det bool, w int) string {
	text := ""

	for _, v := range helpVariants(det) {
		if ansi.StringWidth(v) <= w {
			text = v
			break
		}
	}
	if text == "" {
		text = helpVariants(det)[len(helpVariants(det))-1]
	}

	return sty(fit(text, w), attrDim)
}

func (m Model) filterLine() string {
	status := fmt.Sprintf("%d/%d", len(m.rows), len(m.items))
	sw := m.statusWidth()

	field := fit(m.input.View(), max(m.w-sw-1, 0))
	line := field + " " + sty(strings.Repeat(" ", max(sw-len(status), 0))+status, attrDim)

	return fit(line, m.w)
}

// View implements tea.Model.
func (m Model) View() tea.View {
	var v tea.View

	if m.w <= 0 || m.h <= 0 {
		return v
	}

	l := m.layout()
	left := m.listLines(l)

	rows := make([]string, 0, m.h)

	switch {
	case l.det && l.detX > 0:
		right := m.detailBox(l)
		for i := 0; i < l.listH; i++ {
			rows = append(rows, fit(left[i], l.listW)+right[i])
		}
	case l.det:
		for _, line := range left {
			rows = append(rows, fit(line, m.w))
		}
		rows = append(rows, m.detailBox(l)...)
	default:
		for _, line := range left {
			rows = append(rows, fit(line, m.w))
		}
	}

	rows = append(rows, m.filterLine())
	if l.footer {
		rows = append(rows, footerLine(l.det, m.w))
	}

	v.SetContent(strings.Join(rows, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion

	if c := m.input.Cursor(); c != nil {
		c.Y = l.filterY
		c.X = min(c.X, max(m.w-1, 0))
		v.Cursor = c
	}

	return v
}
