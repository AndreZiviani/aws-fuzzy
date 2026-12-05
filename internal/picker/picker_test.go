package picker

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// fixtureEntries returns made-up instances: names, IDs and addresses do not
// belong to anything real.
func fixtureEntries() []Entry {
	names := []string{"web-alpha", "web-beta", "db-primary", "db-replica", "cache-one", "batch-runner"}
	out := make([]Entry, 0, len(names))

	for i, n := range names {
		ip := fmt.Sprintf("10.0.0.%d", i+10)
		out = append(out, Entry{
			Line: fmt.Sprintf("%s (%s)", n, ip),
			Details: fmt.Sprintf("Name: %s\nInstanceId: i-0000000000000%04d\nPrivateIp: %s\nInstanceType: t3.micro\nTags:\n  - Name: %s\n  - Team: example\nVpc: vpc-00000001\n",
				n, i, ip, n),
		})
	}

	return out
}

// drive feeds messages to a model and keeps track of the quit command.
type drive struct {
	t    *testing.T
	m    Model
	quit bool
}

func newDrive(t *testing.T, w, h int) *drive {
	d := &drive{t: t, m: newModel(fixtureEntries())}
	d.send(tea.WindowSizeMsg{Width: w, Height: h})

	return d
}

func (d *drive) send(msg tea.Msg) {
	d.t.Helper()

	next, cmd := d.m.Update(msg)
	d.m = next.(Model)

	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			d.quit = true
		}
	}
}

func (d *drive) press(keys ...string) {
	d.t.Helper()

	for _, k := range keys {
		d.send(key(k))
	}
}

func (d *drive) typ(s string) {
	d.t.Helper()

	for _, r := range s {
		d.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func key(name string) tea.KeyPressMsg {
	switch name {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "home":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}

	r := []rune(name)
	if len(r) != 1 {
		panic("unknown key " + name)
	}

	return tea.KeyPressMsg{Code: r[0], Text: name}
}

// selectedLine returns the list line of the selected row.
func (d *drive) selectedLine() string {
	return d.m.entries[d.m.rows[d.m.cur].entry].Line
}

func TestKeyNames(t *testing.T) {
	// the helper builds what the real key parser would produce
	for _, k := range []string{"tab", "shift+tab", "enter", "up", "down", "ctrl+c", "g", "G"} {
		if got := key(k).String(); got != k {
			t.Errorf("key(%q).String() = %q", k, got)
		}
	}
}

func TestInitialState(t *testing.T) {
	d := newDrive(t, 80, 20)

	if d.m.focus != paneInput {
		t.Errorf("initial focus = %v, want input", d.m.focus)
	}

	if len(d.m.rows) != 6 {
		t.Fatalf("rows = %d, want 6", len(d.m.rows))
	}

	// the list is filled in reverse: the first instance is the bottom row and
	// it starts selected
	if d.m.cur != 5 {
		t.Errorf("selected row = %d, want 5 (bottom)", d.m.cur)
	}

	if got := d.selectedLine(); got != "web-alpha (10.0.0.10)" {
		t.Errorf("selected = %q", got)
	}

	if got := d.m.entries[d.m.rows[0].entry].Line; !strings.HasPrefix(got, "batch-runner") {
		t.Errorf("top row = %q, want the last instance", got)
	}

	d.press("enter")
	if !d.quit || d.m.chosen != 0 {
		t.Errorf("enter: quit=%v chosen=%d, want quit with entry 0", d.quit, d.m.chosen)
	}
}

func TestAbort(t *testing.T) {
	d := newDrive(t, 80, 20)
	d.press("ctrl+c")

	if !d.quit || d.m.chosen != -1 {
		t.Errorf("quit=%v chosen=%d, want quit with nothing chosen", d.quit, d.m.chosen)
	}
}

func TestAbortFromEveryPane(t *testing.T) {
	for _, tabs := range []int{0, 1, 2} {
		d := newDrive(t, 80, 20)
		for i := 0; i < tabs; i++ {
			d.press("tab")
		}
		d.press("ctrl+c")

		if !d.quit || d.m.chosen != -1 {
			t.Errorf("after %d tabs: quit=%v chosen=%d", tabs, d.quit, d.m.chosen)
		}
	}
}

func TestFilterSelectsBestMatchAtBottom(t *testing.T) {
	d := newDrive(t, 80, 20)
	d.typ("db")

	if n := len(d.m.rows); n < 2 {
		t.Fatalf("rows = %d, want at least the two db instances", n)
	}

	if d.m.cur != len(d.m.rows)-1 {
		t.Errorf("selected row = %d, want the bottom row %d", d.m.cur, len(d.m.rows)-1)
	}

	if got := d.selectedLine(); !strings.HasPrefix(got, "db-") {
		t.Errorf("best match = %q, want a db instance", got)
	}

	d.press("enter")
	if !strings.HasPrefix(d.m.entries[d.m.chosen].Line, "db-") {
		t.Errorf("chosen = %q", d.m.entries[d.m.chosen].Line)
	}
}

func TestFilterHighlightsDetailsOnly(t *testing.T) {
	d := newDrive(t, 80, 20)
	d.typ("replica")

	row := d.m.rows[d.m.cur]
	if !strings.Contains(row.details, "\x1b[") {
		t.Errorf("filtered details carry no highlight: %q", row.details)
	}

	if ansi.Strip(row.details) != d.m.entries[row.entry].Details[:len(ansi.Strip(row.details))] {
		t.Errorf("highlighting changed the text: %q", ansi.Strip(row.details))
	}

	if strings.Contains(d.m.entries[row.entry].Line, "\x1b[") {
		t.Errorf("the list line must stay plain")
	}
}

func TestFilterNoMatch(t *testing.T) {
	d := newDrive(t, 80, 20)
	d.typ("zzzzzzzz")

	if len(d.m.rows) != 0 {
		t.Fatalf("rows = %d, want none", len(d.m.rows))
	}

	// nothing to choose: Enter must not return an instance
	d.press("enter")
	if d.quit || d.m.chosen != -1 {
		t.Errorf("enter on an empty list: quit=%v chosen=%d", d.quit, d.m.chosen)
	}

	// arrows on an empty list must not panic
	d.press("up", "down", "tab", "end", "home", "pgdown")
}

func TestUpDownWrapAround(t *testing.T) {
	d := newDrive(t, 80, 20)

	d.press("down") // bottom row wraps to the top
	if d.m.cur != 0 {
		t.Errorf("down from the bottom: row %d, want 0", d.m.cur)
	}

	d.press("up") // top row wraps to the bottom
	if d.m.cur != 5 {
		t.Errorf("up from the top: row %d, want 5", d.m.cur)
	}

	d.press("up")
	if d.m.cur != 4 || d.selectedLine() != "web-beta (10.0.0.11)" {
		t.Errorf("up: row %d %q", d.m.cur, d.selectedLine())
	}
}

func TestUpDownMoveListFromInputAndFromList(t *testing.T) {
	d := newDrive(t, 80, 20)
	d.press("up")
	fromInput := d.m.cur

	d = newDrive(t, 80, 20)
	d.press("tab", "up")

	if d.m.cur != fromInput {
		t.Errorf("up from list pane: row %d, from input pane: row %d", d.m.cur, fromInput)
	}
}

func TestFocusCycle(t *testing.T) {
	d := newDrive(t, 80, 20)

	want := []pane{paneList, paneDetails, paneInput, paneList}
	for i, w := range want {
		d.press("tab")
		if d.m.focus != w {
			t.Fatalf("tab %d: focus %v, want %v", i+1, d.m.focus, w)
		}
	}

	d.press("shift+tab")
	if d.m.focus != paneInput {
		t.Errorf("shift+tab from list: focus %v, want input", d.m.focus)
	}

	d.press("shift+tab")
	if d.m.focus != paneDetails {
		t.Errorf("shift+tab from input: focus %v, want details", d.m.focus)
	}

	d.press("shift+tab")
	if d.m.focus != paneList {
		t.Errorf("shift+tab from details: focus %v, want list", d.m.focus)
	}
}

func TestTypingOnlyReachesInputWhenFocused(t *testing.T) {
	d := newDrive(t, 80, 20)
	d.press("tab")
	d.typ("db")

	if v := d.m.input.Value(); v != "" {
		t.Errorf("input = %q while the list had focus", v)
	}

	d.press("tab", "tab")
	d.typ("db")
	if v := d.m.input.Value(); v != "db" {
		t.Errorf("input = %q, want db", v)
	}
}

func TestEnterSelectsFromAnyPane(t *testing.T) {
	for tabs := 0; tabs < 3; tabs++ {
		d := newDrive(t, 80, 20)
		d.press("up")
		for i := 0; i < tabs; i++ {
			d.press("tab")
		}
		d.press("enter")

		if !d.quit || d.m.chosen != 1 {
			t.Errorf("after %d tabs: quit=%v chosen=%d, want entry 1", tabs, d.quit, d.m.chosen)
		}
	}
}

func TestListPaneKeys(t *testing.T) {
	d := newDrive(t, 80, 8) // 6 rows of list
	d.press("tab")

	d.press("home")
	if d.m.cur != 0 {
		t.Errorf("home: row %d", d.m.cur)
	}

	d.press("end")
	if d.m.cur != 5 {
		t.Errorf("end: row %d", d.m.cur)
	}

	d.press("home", "pgdown")
	if d.m.cur != 5 {
		t.Errorf("pgdown by a page of 6 from the top: row %d, want 5 (clamped)", d.m.cur)
	}

	d.press("pgup")
	if d.m.cur != 0 {
		t.Errorf("pgup: row %d, want 0 (clamped, no wrap)", d.m.cur)
	}
}

func TestListScrollKeepsSelectionVisible(t *testing.T) {
	d := newDrive(t, 80, 5) // 2 rows of list

	// the selection starts on the bottom row and the view follows it
	if d.m.off != 4 {
		t.Errorf("offset = %d, want 4 so the bottom row shows", d.m.off)
	}

	d.press("up", "up", "up")
	if d.m.cur != 2 || d.m.off != 2 {
		t.Errorf("row %d offset %d, want 2 and 2", d.m.cur, d.m.off)
	}

	d.press("down", "down", "down")
	if d.m.cur != 5 || d.m.off != 4 {
		t.Errorf("row %d offset %d, want 5 and 4", d.m.cur, d.m.off)
	}

	// wheel scrolling cannot push the selection out of view
	d.send(tea.MouseWheelMsg{X: 2, Y: 2, Button: tea.MouseWheelUp})
	if d.m.off != 4 {
		t.Errorf("wheel up moved the view away from the selection: offset %d", d.m.off)
	}
}

func TestDetailsScroll(t *testing.T) {
	d := newDrive(t, 60, 6) // 3 inner rows, the details have 9 lines
	d.press("tab", "tab")

	d.press("j")
	if d.m.dOff != 1 {
		t.Errorf("j: offset %d", d.m.dOff)
	}

	d.press("down", "down")
	if d.m.dOff != 3 {
		t.Errorf("down: offset %d", d.m.dOff)
	}

	d.press("k", "up")
	if d.m.dOff != 1 {
		t.Errorf("k, up: offset %d", d.m.dOff)
	}

	d.press("G")
	last := len(d.m.detailLines()) - 3
	if d.m.dOff != last {
		t.Errorf("G: offset %d, want %d", d.m.dOff, last)
	}

	d.press("down", "down")
	if d.m.dOff != last {
		t.Errorf("down past the end: offset %d, want %d", d.m.dOff, last)
	}

	d.press("g")
	if d.m.dOff != 0 {
		t.Errorf("g: offset %d", d.m.dOff)
	}

	d.press("pgdown")
	if d.m.dOff != 3 {
		t.Errorf("pgdown: offset %d, want one page", d.m.dOff)
	}

	// the scroll position survives a change of selection
	d.press("tab") // input
	d.press("up")
	if d.m.dOff != 3 {
		t.Errorf("offset after another selection: %d", d.m.dOff)
	}

	// up and down move the list, not the details, outside the details pane
	d.press("tab", "tab") // list, then details
	d.press("tab")        // input
	d.press("down")
	if d.m.dOff != 3 {
		t.Errorf("down in the input scrolled the details: %d", d.m.dOff)
	}
}

func TestWordWrapOfDetails(t *testing.T) {
	d := newDrive(t, 24, 12) // right pane 12 wide, 10 inner
	lines := d.m.detailLines()

	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 10 {
			t.Fatalf("line %q is %d wide, pane is 10", l, w)
		}
	}

	if len(lines) <= 9 {
		t.Errorf("%d lines, expected wrapping to add some", len(lines))
	}
}

func TestStyleSurvivesWrap(t *testing.T) {
	lines := wrapLines([]string{"\x1b[31mred text that wraps\x1b[0m plain"}, 8)

	for _, l := range lines[1:] {
		if !strings.HasPrefix(l, "\x1b[31m") && !strings.Contains(l, "plain") {
			t.Errorf("line %q lost the style opened earlier", l)
		}
	}
}

func TestResize(t *testing.T) {
	d := newDrive(t, 80, 20)
	d.press("up", "up")

	d.send(tea.WindowSizeMsg{Width: 40, Height: 6})
	if d.m.w != 40 || d.m.h != 6 {
		t.Fatalf("size = %dx%d", d.m.w, d.m.h)
	}

	if d.m.cur < d.m.off || d.m.cur-d.m.off >= inner(5) {
		t.Errorf("selection %d outside the view starting at %d after a resize", d.m.cur, d.m.off)
	}

	lw, rw, ph := d.m.geometry()
	if lw != 20 || rw != 20 || ph != 5 {
		t.Errorf("geometry = %d %d %d", lw, rw, ph)
	}

	d.send(tea.WindowSizeMsg{Width: 41, Height: 6})
	if lw, rw, _ := d.m.geometry(); lw != 20 || rw != 21 {
		t.Errorf("odd width split = %d/%d, want 20/21", lw, rw)
	}

	// degenerate sizes must not panic
	for _, s := range [][2]int{{0, 0}, {1, 1}, {2, 2}, {3, 1}, {80, 1}} {
		d.send(tea.WindowSizeMsg{Width: s[0], Height: s[1]})
		_ = d.m.View()
	}
}

func TestMouse(t *testing.T) {
	d := newDrive(t, 60, 12) // list pane columns 0-29, rows 0-10, input row 11

	d.send(tea.MouseClickMsg{X: 5, Y: 2, Button: tea.MouseLeft})
	if d.m.focus != paneList {
		t.Errorf("click in the list: focus %v", d.m.focus)
	}

	// 6 rows in a 9-row inner area: the first row is on screen row 1
	if got := d.m.cur; got != 1 {
		t.Errorf("click on screen row 2: selected row %d, want 1", got)
	}

	d.send(tea.MouseClickMsg{X: 40, Y: 3, Button: tea.MouseLeft})
	if d.m.focus != paneDetails {
		t.Errorf("click in the details: focus %v", d.m.focus)
	}

	d.send(tea.MouseClickMsg{X: 10, Y: 11, Button: tea.MouseLeft})
	if d.m.focus != paneInput || !d.m.input.Focused() {
		t.Errorf("click on the input: focus %v", d.m.focus)
	}

	// a click below the last row selects nothing
	d.send(tea.MouseClickMsg{X: 5, Y: 9, Button: tea.MouseLeft})
	if d.m.cur != 1 {
		t.Errorf("click on an empty row changed the selection to %d", d.m.cur)
	}
}

func TestInputEditing(t *testing.T) {
	d := newDrive(t, 80, 20)
	d.typ("abc")
	d.send(tea.KeyPressMsg{Code: tea.KeyBackspace})

	if v := d.m.input.Value(); v != "ab" {
		t.Errorf("input = %q after backspace", v)
	}

	d.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if v := d.m.input.Value(); v != "" {
		t.Errorf("input = %q after ctrl+u", v)
	}

	// emptying the input restores the full list with the first instance selected
	d.typ("db")
	d.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	d.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if len(d.m.rows) != 6 || d.selectedLine() != "web-alpha (10.0.0.10)" {
		t.Errorf("after clearing: %d rows, selected %q", len(d.m.rows), d.selectedLine())
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()

	path := filepath.Join("testdata", name+".golden")

	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}

	if string(want) != got {
		t.Errorf("%s differs from the golden file; run with -update if the change is intended\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func plain(m Model) string { return ansi.Strip(m.View().Content) }

func TestRenderInitial(t *testing.T) {
	d := newDrive(t, 60, 12)
	golden(t, "initial", plain(d.m))
}

func TestRenderFilteredDetailsFocused(t *testing.T) {
	d := newDrive(t, 60, 12)
	d.typ("db")
	d.press("tab", "tab")
	golden(t, "filtered-details-focused", plain(d.m))
}

func TestRenderNoMatch(t *testing.T) {
	d := newDrive(t, 40, 6)
	d.typ("zzzzzzzz")
	d.press("tab")
	golden(t, "no-match", plain(d.m))
}

func TestRenderStyles(t *testing.T) {
	d := newDrive(t, 60, 12)
	d.typ("db")

	out := d.m.View().Content

	checks := map[string]string{
		"selected row is bold white on slate": "\x1b[0;1;97;48;2;47;79;79m",
		"other rows are dark gray":            "\x1b[0;38;2;169;169;169;40m",
		"match highlight is red":              "\x1b[31m",
		"input prompt is yellow":              "\x1b[93",
		"input field is white on blue":        "\x1b[97",
	}
	for what, seq := range checks {
		if !strings.Contains(out, seq) {
			t.Errorf("%s: %q not found", what, seq)
		}
	}

	if !strings.Contains(out, "┌") || strings.Contains(out, "╔") {
		t.Errorf("with the input focused no pane may have the double border")
	}

	d.press("tab")
	if out := d.m.View().Content; !strings.Contains(out, "╔") {
		t.Errorf("a focused pane has the double border")
	}

	if c := d.m.View().Cursor; c != nil {
		t.Errorf("cursor shown while the list has focus: %+v", c)
	}

	d.press("tab", "tab")
	if c := d.m.View().Cursor; c == nil || c.Y != 11 {
		t.Errorf("cursor = %+v, want it on the input row", c)
	}
}

func TestViewFitsTheWindow(t *testing.T) {
	for _, s := range [][2]int{{80, 24}, {60, 12}, {41, 7}, {20, 4}} {
		d := newDrive(t, s[0], s[1])
		d.typ("web")

		lines := strings.Split(plain(d.m), "\n")
		if len(lines) != s[1] {
			t.Errorf("%dx%d: %d lines", s[0], s[1], len(lines))
		}

		for i, l := range lines {
			if w := ansi.StringWidth(l); w != s[0] {
				t.Errorf("%dx%d: line %d is %d wide", s[0], s[1], i, w)
			}
		}
	}
}

// TestProgram runs the real Bubble Tea loop against pipes, so key decoding,
// the quit command and the final model are exercised together.
func TestProgram(t *testing.T) {
	run := func(input string) Model {
		t.Helper()

		var out bytes.Buffer
		p := tea.NewProgram(newModel(fixtureEntries()),
			tea.WithInput(strings.NewReader(input)),
			tea.WithOutput(&out),
			tea.WithWindowSize(60, 12),
			tea.WithoutSignalHandler(),
		)

		final, err := p.Run()
		if err != nil {
			t.Fatal(err)
		}

		return final.(Model)
	}

	if m := run("db\r"); m.chosen < 0 || !strings.HasPrefix(m.entries[m.chosen].Line, "db-") {
		t.Errorf("typing db then Enter chose %d", m.chosen)
	}

	if m := run("\x1b[A\r"); m.chosen != 1 {
		t.Errorf("up then Enter chose %d, want 1", m.chosen)
	}

	if m := run("\x03"); m.chosen != -1 {
		t.Errorf("ctrl+c chose %d, want nothing", m.chosen)
	}
}
