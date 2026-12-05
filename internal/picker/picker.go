// Package picker is the interactive instance picker shared by the ssh and ssm
// commands: a filterable table, the details of the highlighted item, and a
// filter line at the bottom. Typing always edits the filter.
package picker

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/AndreZiviani/fzf-wrapper/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/junegunn/fzf/src/algo"
)

// ErrAborted is returned by Pick when the user leaves without choosing.
var ErrAborted = errors.New("aborting by user request")

// Column is one column of the table. Columns are listed in priority order:
// when the terminal is too narrow the last ones are dropped first.
type Column struct {
	Title string
	// Max caps the width of the column, 0 means 40.
	Max int
	// Required columns are never dropped.
	Required bool
}

// Field is one line of the details pane.
type Field struct {
	Key, Value string
	// Col, when set to the title of a column, says this field repeats that
	// cell: it is not searched twice and takes its highlighting from the cell.
	Col string
	// KeyValue makes the field searchable as "Key=Value".
	KeyValue bool
	// Hint names the field when a filter matches it and the table does not
	// show it. Empty means the lower-cased key followed by the value.
	Hint string
	// NoSearch makes the field display only: no filter matches it.
	NoSearch bool
	// IDPrefixes marks an opaque identifier that would only add noise to a
	// short filter. With KeyValue the key is the identifier and the value is
	// still searched; without it the whole value is the identifier. It is
	// searched only while some term of the filter starts with one of the
	// prefixes, compared ignoring case. NoSearch wins over it.
	IDPrefixes []string
}

// Group is a titled block of fields in the details pane.
type Group struct {
	Name   string
	Fields []Field
}

// Item is one selectable thing.
type Item struct {
	Title  string   // title of the details pane
	Cells  []string // one per column
	Groups []Group
}

// Pick shows the picker and returns the index of the chosen item, or
// ErrAborted.
func Pick(cols []Column, items []Item) (int, error) {
	final, err := tea.NewProgram(newModel(cols, items)).Run()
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

// fzfInput adapts the search texts to the matcher.
type fzfInput []string

func (f fzfInput) FzfInputList() []string { return f }
func (f fzfInput) FzfInputLen() int       { return len(f) }

// row is one line of the table. Rows are stored top to bottom, the reverse of
// the ranking: the best match is the last row, next to the filter.
type row struct {
	item int
	hits map[int][]int // piece -> matched rune offsets
}

// variant is the search text of every item for one set of unlocked prefixes.
type variant struct {
	ix    []index
	texts fzfInput
}

// Model is the Bubble Tea model of the picker.
type Model struct {
	cols  []Column
	items []Item
	ix    []index // the indexes of the filter that produced the rows
	natW  []int   // natural width of each column over all items

	// Identifier fields are searched only when the filter starts like one,
	// so the search text depends on the filter. The prefixes are those the
	// items declare, lower case; variants holds the indexes and texts built
	// for each set of prefixes the filter has started so far.
	prefixes []string
	variants map[string]*variant
	given    *variant // the variant the matcher was given

	fz    *fzfwrapper.Wrapper
	input textinput.Model
	color bool

	rows   []row
	cur    int // selected row
	off    int // first visible row
	reveal bool

	dOff int // first visible line of the details pane

	w, h int

	chosen int // item index, -1 until Enter
}

// colorEnabled follows https://no-color.org: any non-empty NO_COLOR turns the
// colours off. Bold, underline and reverse video stay.
func colorEnabled() bool { return os.Getenv("NO_COLOR") == "" }

// initMatcher sets up the bonuses of the fuzzy matcher, which the matcher
// library leaves unset until asked. The wrapper does not ask.
var initMatcher = sync.OnceFunc(func() { algo.Init("default") })

func newModel(cols []Column, items []Item) Model {
	initMatcher()

	in := textinput.New()
	in.Prompt = "> "
	in.SetVirtualCursor(false)
	plain := lipgloss.NewStyle()
	state := textinput.StyleState{
		Text:        plain,
		Placeholder: plain,
		Suggestion:  plain,
		Prompt:      lipgloss.NewStyle().Bold(true),
	}
	in.SetStyles(textinput.Styles{
		Focused: state,
		Blurred: state,
		Cursor:  textinput.CursorStyle{Shape: tea.CursorBlock},
	})
	in.Focus()

	m := Model{
		cols:   cols,
		items:  items,
		input:  in,
		color:  colorEnabled(),
		chosen: -1,
		natW:   make([]int, len(cols)),
	}

	seen := map[string]bool{}

	for _, it := range items {
		for _, g := range it.Groups {
			for _, f := range g.Fields {
				for _, p := range f.IDPrefixes {
					if p = strings.ToLower(p); p != "" && !seen[p] {
						seen[p] = true
						m.prefixes = append(m.prefixes, p)
					}
				}
			}
		}

		for c := range cols {
			if c < len(it.Cells) {
				m.natW[c] = max(m.natW[c], ansi.StringWidth(clean(it.Cells[c])))
			}
		}
	}

	for c, col := range cols {
		limit := col.Max
		if limit <= 0 {
			limit = 40
		}
		m.natW[c] = min(max(m.natW[c], utf8.RuneCountInString(col.Title)), limit)
	}

	m.fz = fzfwrapper.NewWrapper(fzfwrapper.WithSortBy(fzfwrapper.ByScore, fzfwrapper.ByPosition, fzfwrapper.ByLength))
	m.variants = map[string]*variant{}
	m.refilter()

	return m
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd { return nil }

// unlockedBy returns the identifier prefixes the filter starts: those some
// term begins with. The matcher splits the filter into terms at single
// spaces and requires all of them, each anywhere in the search text, so a
// prefix typed in any term opens its fields for every term.
func (m Model) unlockedBy(filter string) []string {
	var out []string

	for _, p := range m.prefixes {
		for _, term := range strings.Split(strings.ToLower(filter), " ") {
			if strings.HasPrefix(term, p) {
				out = append(out, p)

				break
			}
		}
	}

	return out
}

// searchText returns the variant for the given unlocked prefixes, building
// it the first time.
func (m *Model) searchText(unlocked []string) *variant {
	key := strings.Join(unlocked, "\x00")
	if v, ok := m.variants[key]; ok {
		return v
	}

	active := make(map[string]bool, len(unlocked))
	for _, p := range unlocked {
		active[p] = true
	}

	v := &variant{}
	for _, it := range m.items {
		ix := buildIndex(m.cols, it, active)
		v.ix = append(v.ix, ix)
		v.texts = append(v.texts, ix.text)
	}

	m.variants[key] = v

	return v
}

// refilter rebuilds the rows from the filter text. The selection goes to the
// best match, which is the bottom row.
func (m *Model) refilter() {
	text := m.input.Value()

	v := m.searchText(m.unlockedBy(text))
	m.ix = v.ix
	if v != m.given {
		// the wrapper reads its input when it matches, so it only needs to
		// be handed a new one when the variant changes
		m.given = v
		m.fz.SetInput(v.texts)
	}

	if strings.TrimSpace(text) == "" {
		m.rows = make([]row, 0, len(m.items))
		for i := len(m.items) - 1; i >= 0; i-- {
			m.rows = append(m.rows, row{item: i})
		}
	} else {
		m.fz.SetPattern(foldCase(text)) // the matcher compares the pattern as given
		results, _ := m.fz.Fuzzy()

		m.rows = make([]row, 0, len(results))
		for i := len(results) - 1; i >= 0; i-- {
			it := int(results[i].Item.Index())
			r := row{item: it}
			if results[i].Pos != nil {
				r.hits = m.ix[it].hits(*results[i].Pos)
			}
			m.rows = append(m.rows, r)
		}
	}

	m.cur = max(len(m.rows)-1, 0)
	m.reveal = true
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.reveal = true
	case tea.KeyPressMsg:
		m, cmd = m.key(msg)
	case tea.PasteMsg:
		m = m.editInput(msg)
	case tea.MouseClickMsg:
		m.click(msg.Mouse())
	case tea.MouseWheelMsg:
		m.wheel(msg.Mouse())
	}

	m.settle()

	return m, cmd
}

// editInput forwards a message to the filter and refilters when the text
// changed.
func (m Model) editInput(msg tea.Msg) Model {
	before := m.input.Value()
	m.input, _ = m.input.Update(msg)
	if m.input.Value() != before {
		m.refilter()
		m.dOff = 0
	}

	return m
}

func (m Model) key(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch k := msg.String(); k {
	case "ctrl+c", "esc":
		return m, tea.Quit
	case "enter":
		// With no rows there is nothing to choose.
		if len(m.rows) == 0 {
			return m, nil
		}
		m.chosen = m.rows[m.cur].item
		return m, tea.Quit
	case "up", "ctrl+p", "ctrl+k":
		m.move(-1)
	case "down", "ctrl+n", "ctrl+j":
		m.move(1)
	case "pgup":
		m.page(-1)
	case "pgdown":
		m.page(1)
	case "shift+up":
		m.dOff--
	case "shift+down":
		m.dOff++
	case "ctrl+u":
		m.dOff -= m.detailsPage()
	case "ctrl+d":
		m.dOff += m.detailsPage()
	case "tab", "shift+tab":
		// unbound on purpose
	default:
		m = m.editInput(msg)
	}

	return m, nil
}

// move moves the selection by one row, wrapping around at both ends.
func (m *Model) move(d int) {
	n := len(m.rows)
	if n == 0 {
		return
	}

	m.cur = (m.cur + d + n) % n
	m.reveal = true
	m.dOff = 0
}

// page moves the selection by a screenful, stopping at the ends.
func (m *Model) page(d int) {
	n := len(m.rows)
	if n == 0 {
		return
	}

	m.cur = min(max(m.cur+d*max(m.visible(), 1), 0), n-1)
	m.reveal = true
	m.dOff = 0
}

func (m Model) detailsPage() int {
	l := m.layout()
	return max((l.detH-2)/2, 1)
}

// settle brings the scroll positions back into range.
func (m *Model) settle() {
	vis := m.visible()
	n := len(m.rows)

	if m.reveal && vis > 0 {
		if m.cur < m.off {
			m.off = m.cur
		} else if m.cur-m.off >= vis {
			m.off = m.cur + 1 - vis
		}
	}
	m.reveal = false
	m.off = min(max(m.off, 0), max(n-vis, 0))

	if l := m.layout(); l.det {
		m.dOff = min(max(m.dOff, 0), max(len(m.detailLines(l.detW-2))-(l.detH-2), 0))
	} else {
		m.dOff = 0
	}

	m.input.SetWidth(max(m.w-ansi.StringWidth(m.input.Prompt)-m.statusWidth()-2, 1))
}

func (m *Model) click(ms tea.Mouse) {
	if ms.Button != tea.MouseLeft {
		return
	}

	if i, ok := m.rowAt(ms.X, ms.Y); ok {
		m.cur = i
		m.dOff = 0
	}
}

func (m *Model) wheel(ms tea.Mouse) {
	l := m.layout()

	step := 0
	switch ms.Button {
	case tea.MouseWheelUp:
		step = -1
	case tea.MouseWheelDown:
		step = 1
	default:
		return
	}

	switch {
	case ms.Y >= 0 && ms.Y < l.listH && ms.X < l.listW:
		m.off += step
	case l.det && ms.X >= l.detX && ms.X < l.detX+l.detW && ms.Y >= l.detY && ms.Y < l.detY+l.detH:
		m.dOff += step
	}
}
