package picker

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func fixtureColumns() []Column {
	return []Column{
		{Title: "Name", Max: 32, Required: true},
		{Title: "Private IP", Required: true},
		{Title: "Instance ID", Max: 0},
		{Title: "Type"},
		{Title: "AZ"},
	}
}

// fixtureItems returns made-up instances: names, IDs and addresses do not
// belong to anything real.
func fixtureItems() []Item {
	type inst struct{ name, typ, az, team string }

	data := []inst{
		{"web-alpha", "t3.micro", "eu-west-1a", "storefront"},
		{"web-beta", "t3.micro", "eu-west-1b", "storefront"},
		{"db-primary", "m5.xlarge", "eu-west-1a", "payments"},
		{"db-replica", "m5.xlarge", "eu-west-1b", "payments"},
		{"cache-one", "r6g.large", "eu-west-1c", "platform"},
		{"batch-runner", "c5.2xlarge", "eu-west-1a", "platform"},
	}

	out := make([]Item, 0, len(data))

	for i, d := range data {
		id := fmt.Sprintf("i-0abc%013d", i)
		ip := fmt.Sprintf("10.0.%d.%d", i, 10+i)

		out = append(out, Item{
			Title: d.name,
			Cells: []string{d.name, ip, id, d.typ, d.az},
			Groups: []Group{
				{Name: "Identity", Fields: []Field{
					{Key: "Name", Value: d.name, Col: "Name"},
					{Key: "Instance ID", Value: id, Col: "Instance ID"},
					{Key: "Type", Value: d.typ, Col: "Type"},
					{Key: "AMI", Value: "ami-0fedcba9876543210"},
				}},
				{Name: "Network", Fields: []Field{
					{Key: "Private IP", Value: ip, Col: "Private IP"},
					{Key: "Subnet", Value: fmt.Sprintf("subnet-%08d", i)},
				}},
				{Name: "Security groups", Fields: []Field{
					{Key: "sg-0000000" + fmt.Sprint(i), Value: "default", KeyValue: true, Hint: "sg default"},
				}},
				{Name: "Tags", Fields: []Field{
					{Key: "Name", Value: d.name, KeyValue: true, Hint: "tag Name=" + d.name},
					{Key: "Team", Value: d.team, KeyValue: true, Hint: "tag Team=" + d.team},
				}},
			},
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
	t.Helper()

	d := &drive{t: t, m: newModel(fixtureColumns(), fixtureItems())}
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

var named = map[string]tea.KeyPressMsg{
	"tab":        {Code: tea.KeyTab},
	"shift+tab":  {Code: tea.KeyTab, Mod: tea.ModShift},
	"enter":      {Code: tea.KeyEnter},
	"esc":        {Code: tea.KeyEscape},
	"up":         {Code: tea.KeyUp},
	"down":       {Code: tea.KeyDown},
	"shift+up":   {Code: tea.KeyUp, Mod: tea.ModShift},
	"shift+down": {Code: tea.KeyDown, Mod: tea.ModShift},
	"pgup":       {Code: tea.KeyPgUp},
	"pgdown":     {Code: tea.KeyPgDown},
	"backspace":  {Code: tea.KeyBackspace},
	"ctrl+c":     {Code: 'c', Mod: tea.ModCtrl},
	"ctrl+p":     {Code: 'p', Mod: tea.ModCtrl},
	"ctrl+n":     {Code: 'n', Mod: tea.ModCtrl},
	"ctrl+k":     {Code: 'k', Mod: tea.ModCtrl},
	"ctrl+j":     {Code: 'j', Mod: tea.ModCtrl},
	"ctrl+u":     {Code: 'u', Mod: tea.ModCtrl},
	"ctrl+d":     {Code: 'd', Mod: tea.ModCtrl},
}

func key(name string) tea.KeyPressMsg {
	if k, ok := named[name]; ok {
		return k
	}

	return tea.KeyPressMsg{Code: []rune(name)[0], Text: name}
}

func (d *drive) selected() string {
	return d.m.items[d.m.rows[d.m.cur].item].Cells[0]
}

func (d *drive) plain() string { return ansi.Strip(d.m.View().Content) }

func TestKeyNames(t *testing.T) {
	// the helper builds what the real key parser would produce
	for name, k := range named {
		if got := k.String(); got != name {
			t.Errorf("%q builds a key that reads %q", name, got)
		}
	}
}

func TestInitialState(t *testing.T) {
	d := newDrive(t, 140, 30)

	if len(d.m.rows) != 6 {
		t.Fatalf("rows = %d, want 6", len(d.m.rows))
	}

	// the list is filled in reverse: the first item is the bottom row and it
	// starts selected
	if d.m.cur != 5 || d.selected() != "web-alpha" {
		t.Errorf("selected row %d %q, want the bottom row web-alpha", d.m.cur, d.selected())
	}

	d.press("enter")
	if !d.quit || d.m.chosen != 0 {
		t.Errorf("enter: quit=%v chosen=%d, want quit with item 0", d.quit, d.m.chosen)
	}
}

func TestAbort(t *testing.T) {
	for _, k := range []string{"esc", "ctrl+c"} {
		d := newDrive(t, 140, 30)
		d.typ("db")
		d.press(k)

		if !d.quit || d.m.chosen != -1 {
			t.Errorf("%s: quit=%v chosen=%d, want quit with nothing chosen", k, d.quit, d.m.chosen)
		}
	}
}

func TestTypingAlwaysGoesToTheFilter(t *testing.T) {
	d := newDrive(t, 140, 30)

	// Tab is unbound: it neither moves a focus nor edits the filter
	d.press("tab", "shift+tab")
	d.typ("db")
	d.press("tab")
	d.typ("-r")

	if v := d.m.input.Value(); v != "db-r" {
		t.Errorf("filter = %q, want db-r", v)
	}
}

func TestFilterSelectsBestMatchAtBottom(t *testing.T) {
	d := newDrive(t, 140, 30)
	d.typ("db")

	if len(d.m.rows) < 2 {
		t.Fatalf("rows = %d, want at least the two db instances", len(d.m.rows))
	}

	if d.m.cur != len(d.m.rows)-1 {
		t.Errorf("selected row %d, want the bottom row %d", d.m.cur, len(d.m.rows)-1)
	}

	if got := d.selected(); !strings.HasPrefix(got, "db-") {
		t.Errorf("best match = %q, want a db instance", got)
	}

	d.press("enter")
	if !strings.HasPrefix(d.m.items[d.m.chosen].Cells[0], "db-") {
		t.Errorf("chosen = %q", d.m.items[d.m.chosen].Cells[0])
	}
}

func TestFilterNoMatch(t *testing.T) {
	d := newDrive(t, 140, 30)
	d.typ("zzzzzzzz")

	if len(d.m.rows) != 0 {
		t.Fatalf("rows = %d, want none", len(d.m.rows))
	}

	d.press("enter")
	if d.quit || d.m.chosen != -1 {
		t.Errorf("enter on an empty list: quit=%v chosen=%d", d.quit, d.m.chosen)
	}

	// movement on an empty list must not panic
	d.press("up", "down", "ctrl+p", "ctrl+n", "pgup", "pgdown", "shift+up", "ctrl+d")

	if !strings.Contains(d.plain(), "no matches") || !strings.Contains(d.plain(), "0/6") {
		t.Errorf("an empty result must say so:\n%s", d.plain())
	}
}

func TestClearingTheFilterRestoresTheList(t *testing.T) {
	d := newDrive(t, 140, 30)
	d.typ("db")
	d.press("backspace", "backspace")

	if len(d.m.rows) != 6 || d.selected() != "web-alpha" {
		t.Errorf("%d rows, selected %q", len(d.m.rows), d.selected())
	}
}

func TestSelectionKeys(t *testing.T) {
	up := []string{"up", "ctrl+p", "ctrl+k"}
	down := []string{"down", "ctrl+n", "ctrl+j"}

	for _, k := range up {
		d := newDrive(t, 140, 30)
		d.press(k)
		if d.m.cur != 4 || d.selected() != "web-beta" {
			t.Errorf("%s: row %d %q, want row 4 web-beta", k, d.m.cur, d.selected())
		}
	}

	for _, k := range down {
		d := newDrive(t, 140, 30)
		d.press(k) // the bottom row wraps to the top
		if d.m.cur != 0 {
			t.Errorf("%s from the bottom: row %d, want 0", k, d.m.cur)
		}

		d.press("up") // and back around
		if d.m.cur != 5 {
			t.Errorf("up from the top: row %d, want 5", d.m.cur)
		}
	}
}

func TestPaging(t *testing.T) {
	d := newDrive(t, 140, 8) // list area 6 rows: header and 5 rows

	if v := d.m.visible(); v != 5 {
		t.Fatalf("visible = %d, want 5", v)
	}

	d.press("pgup")
	if d.m.cur != 0 {
		t.Errorf("pgup from the bottom: row %d, want 0 (6 rows, a page is 5)", d.m.cur)
	}

	d.press("pgup")
	if d.m.cur != 0 {
		t.Errorf("pgup at the top: row %d, want 0 (no wrap)", d.m.cur)
	}

	d.press("pgdown", "pgdown")
	if d.m.cur != 5 {
		t.Errorf("pgdown twice: row %d, want 5 (clamped)", d.m.cur)
	}
}

func TestListFollowsTheSelection(t *testing.T) {
	d := newDrive(t, 140, 7) // 4 table rows

	if d.m.off != 2 {
		t.Errorf("offset = %d, want 2 so the bottom row shows", d.m.off)
	}

	d.press("up", "up", "up", "up", "up")
	if d.m.cur != 0 || d.m.off != 0 {
		t.Errorf("row %d offset %d, want 0 and 0", d.m.cur, d.m.off)
	}

	d.press("up") // wraps to the bottom
	if d.m.cur != 5 || d.m.off != 2 {
		t.Errorf("row %d offset %d, want 5 and 2", d.m.cur, d.m.off)
	}
}

func TestDetailsScroll(t *testing.T) {
	d := newDrive(t, 140, 12) // details inner height 8, more lines than that
	l := d.m.layout()
	inner := l.detH - 2
	total := len(d.m.detailLines(l.detW - 2))

	if total <= inner {
		t.Fatalf("fixture has %d detail lines for %d rows: nothing to scroll", total, inner)
	}

	d.press("shift+down", "shift+down")
	if d.m.dOff != 2 {
		t.Errorf("shift+down twice: offset %d", d.m.dOff)
	}

	d.press("shift+up")
	if d.m.dOff != 1 {
		t.Errorf("shift+up: offset %d", d.m.dOff)
	}

	d.press("ctrl+d")
	if d.m.dOff != 1+inner/2 {
		t.Errorf("ctrl+d: offset %d, want %d", d.m.dOff, 1+inner/2)
	}

	d.press("ctrl+d", "ctrl+d", "ctrl+d", "ctrl+d")
	if d.m.dOff != total-inner {
		t.Errorf("scrolling past the end: offset %d, want %d", d.m.dOff, total-inner)
	}

	d.press("ctrl+u", "ctrl+u", "ctrl+u", "ctrl+u", "ctrl+u", "ctrl+u")
	if d.m.dOff != 0 {
		t.Errorf("scrolling past the start: offset %d", d.m.dOff)
	}

	// another selection starts at the top of its details
	d.press("shift+down", "shift+down", "up")
	if d.m.dOff != 0 {
		t.Errorf("a new selection kept the scroll: offset %d", d.m.dOff)
	}
}

func TestLayouts(t *testing.T) {
	cases := []struct {
		w, h     int
		det      bool
		side     bool
		listH    int
		footer   bool
		describe string
	}{
		{140, 30, true, true, 28, true, "wide: details beside the table"},
		{100, 30, true, true, 28, true, "exactly 100 columns is still wide"},
		{99, 30, true, false, 0, true, "narrow: details under the table"},
		{80, 24, true, false, 0, true, "80x24 stacks"},
		{80, 12, false, false, 10, true, "narrow and short: details hidden"},
		{140, 6, false, false, 4, true, "wide but too short: details hidden"},
		{80, 4, false, false, 3, false, "no room for the footer"},
		{20, 1, false, false, 0, false, "only the filter"},
	}

	for _, c := range cases {
		d := newDrive(t, c.w, c.h)
		l := d.m.layout()

		if l.det != c.det {
			t.Errorf("%s: details shown = %v, want %v", c.describe, l.det, c.det)
		}

		if l.det && (l.detX > 0) != c.side {
			t.Errorf("%s: side by side = %v, want %v", c.describe, l.detX > 0, c.side)
		}

		if l.det && !c.side && l.detY != l.listH {
			t.Errorf("%s: stacked details start at %d, table ends at %d", c.describe, l.detY, l.listH)
		}

		if c.listH > 0 && l.listH != c.listH {
			t.Errorf("%s: list height %d, want %d", c.describe, l.listH, c.listH)
		}

		if l.footer != c.footer {
			t.Errorf("%s: footer = %v, want %v", c.describe, l.footer, c.footer)
		}
	}
}

func TestStackedRenderPutsTheDetailsUnderTheTable(t *testing.T) {
	d := newDrive(t, 80, 24)
	lines := strings.Split(d.plain(), "\n")

	table, details := -1, -1

	for i, l := range lines {
		if strings.Contains(l, "Private IP") && strings.Contains(l, "Name") {
			table = i
		}
		if strings.HasPrefix(l, "┌") {
			details = i
		}
	}

	if table < 0 || details < 0 || table >= details {
		t.Errorf("table header at line %d, details border at line %d:\n%s", table, details, d.plain())
	}
}

func titles(cols []colLayout, m Model) []string {
	var out []string
	for _, c := range cols {
		out = append(out, m.cols[c.idx].Title)
	}

	return out
}

func TestColumnsDropFromTheRight(t *testing.T) {
	d := newDrive(t, 140, 30)

	// natural widths: 12, 10, 19, 10, 10 plus two spaces between columns
	cases := []struct {
		listW int
		want  []string
	}{
		{200, []string{"Name", "Private IP", "Instance ID", "Type", "AZ"}},
		{12 + 10 + 19 + 10 + 10 + 8 + 2, []string{"Name", "Private IP", "Instance ID", "Type", "AZ"}},
		{12 + 10 + 19 + 10 + 10 + 8 + 1, []string{"Name", "Private IP", "Instance ID", "Type"}},
		{12 + 10 + 19 + 6 + 2, []string{"Name", "Private IP", "Instance ID"}},
		{12 + 10 + 4 + 2, []string{"Name", "Private IP"}},
		{20, []string{"Name", "Private IP"}}, // required columns stay even when cramped
		{5, []string{"Name", "Private IP"}},
	}

	for _, c := range cases {
		cols, _ := d.m.columns(c.listW)
		if got := titles(cols, d.m); strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("list width %d: columns %v, want %v", c.listW, got, c.want)
		}
	}
}

func TestRowsAreTruncatedWithAnEllipsisNeverWrapped(t *testing.T) {
	items := fixtureItems()
	items[0].Cells[0] = "a-very-long-instance-name-that-does-not-fit-anywhere-at-all"

	m := newModel(fixtureColumns(), items)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	m = next.(Model)

	out := ansi.Strip(m.View().Content)
	if !strings.Contains(out, "…") {
		t.Errorf("a long name must end in an ellipsis:\n%s", out)
	}

	lines := strings.Split(out, "\n")
	if len(lines) != 12 {
		t.Errorf("%d lines, want 12", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 60 {
			t.Errorf("line %d is %d wide", i, w)
		}
	}
}

func TestMatchesAreHighlightedInTheRow(t *testing.T) {
	d := newDrive(t, 140, 30)
	d.typ("replica")

	out := d.m.View().Content
	// the selected row is reversed, the matched letters are bold underlined red
	if !strings.Contains(out, "\x1b[7;1m") {
		t.Errorf("the selected row is not reversed and bold")
	}

	if !strings.Contains(out, "\x1b[7;1;4;31m") {
		t.Errorf("matched letters of the selected row are not styled: %q", out)
	}

	// a row where the match is in a visible column carries no hint
	if strings.Contains(d.plain(), "tag Name=db-replica") {
		t.Errorf("a match shown in the table must not be hinted:\n%s", d.plain())
	}
}

func TestHintNamesAMatchTheTableDoesNotShow(t *testing.T) {
	d := newDrive(t, 140, 30)
	d.typ("payments")

	if got := d.selected(); !strings.HasPrefix(got, "db-") {
		t.Fatalf("selected %q, want one of the payments instances", got)
	}

	out := d.plain()
	if !strings.Contains(out, "tag Team=payments") {
		t.Errorf("no hint for a match in a tag:\n%s", out)
	}

	// the details pane shows the same match
	if !strings.Contains(d.m.View().Content, "\x1b[1;4;31mpayments") {
		t.Errorf("the match is not highlighted in the details")
	}
}

func TestHintForAColumnThatWasDropped(t *testing.T) {
	d := newDrive(t, 50, 20) // narrow: the table loses its right columns
	d.typ("c5.2xl")

	cols, _ := d.m.columns(50)
	for _, c := range titles(cols, d.m) {
		if c == "Type" {
			t.Fatalf("the Type column still fits at this width: %v", titles(cols, d.m))
		}
	}

	if !strings.Contains(d.plain(), "type c5.2xlarge") {
		t.Errorf("a match in a dropped column has no hint:\n%s", d.plain())
	}
}

func TestHintTakesRoomFromColumns(t *testing.T) {
	d := newDrive(t, 140, 30)
	_, hintW := d.m.columns(60)
	if hintW != 0 {
		t.Errorf("no filter, but %d columns are held back for a hint", hintW)
	}

	d.typ("payments")
	cols, hintW := d.m.columns(60)
	if hintW < len("tag Team=payments") {
		t.Errorf("hint room %d, want the whole hint to fit (columns kept: %v)", hintW, titles(cols, d.m))
	}

	if got := titles(cols, d.m); len(got) < 2 {
		t.Errorf("required columns lost: %v", got)
	}
}

func TestStatusAndFooter(t *testing.T) {
	d := newDrive(t, 140, 30)
	lines := strings.Split(d.plain(), "\n")

	if f := lines[len(lines)-1]; !strings.Contains(f, "Enter choose") || !strings.Contains(f, "Esc quit") {
		t.Errorf("footer = %q", f)
	}

	if f := lines[len(lines)-2]; !strings.HasPrefix(f, "> ") || !strings.HasSuffix(strings.TrimRight(f, " "), "6/6") {
		t.Errorf("filter line = %q", f)
	}

	d.typ("db")
	lines = strings.Split(d.plain(), "\n")
	want := fmt.Sprintf("%d/6", len(d.m.rows))
	if f := lines[len(lines)-2]; !strings.HasSuffix(strings.TrimRight(f, " "), want) {
		t.Errorf("filter line = %q, want it to end in %s", f, want)
	}
}

func TestDetailsAreStructured(t *testing.T) {
	d := newDrive(t, 140, 30)
	out := d.plain()

	for _, want := range []string{"Identity", "Network", "Security groups", "Tags", "┌─ web-alpha "} {
		if !strings.Contains(out, want) {
			t.Errorf("details lack %q:\n%s", want, out)
		}
	}

	// the values of different keys start in the same column
	l := d.m.layout()
	it := d.m.items[d.m.rows[d.m.cur].item]
	want := map[string]string{"Instance ID": it.Cells[2], "Type": it.Cells[3], "AMI": "ami-0fedcba9876543210", "Subnet": "subnet-00000000"}

	var cols []int
	for _, line := range d.m.detailLines(l.detW - 2) {
		s := ansi.Strip(line)
		for k, v := range want {
			if strings.HasPrefix(s, k+" ") {
				cols = append(cols, strings.Index(s, v))
			}
		}
	}

	if len(cols) != len(want) {
		t.Fatalf("found %d of %d keys", len(cols), len(want))
	}
	for _, c := range cols {
		if c != cols[0] || c < 0 {
			t.Fatalf("values start in different columns: %v", cols)
		}
	}

	// tags come sorted by key
	if i, j := strings.LastIndex(out, "Name         web-alpha"), strings.Index(out, "Team         storefront"); i < 0 || j < 0 || i > j {
		t.Errorf("tags are not sorted by key:\n%s", out)
	}
}

func TestIDsAreNotSplitAfterThePrefix(t *testing.T) {
	d := newDrive(t, 140, 30)
	l := d.m.layout()

	for _, line := range d.m.detailLines(l.detW - 2) {
		s := ansi.Strip(line)
		if strings.HasSuffix(strings.TrimRight(s, " "), "i-") {
			t.Errorf("line ends with a bare id prefix: %q", s)
		}
	}

	// a value that does not fit in its column wraps there, indented
	lines := wrapLines([]string{"alpha beta gamma delta"}, 11)
	if len(lines) != 2 || lines[0] != "alpha beta" || lines[1] != "gamma delta" {
		t.Errorf("wrap = %q", lines)
	}
}

func TestNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")

	d := newDrive(t, 140, 30)
	d.typ("db")

	out := d.m.View().Content
	if seq, ok := findColor(out); ok {
		t.Errorf("NO_COLOR set but the output carries a colour: %q", seq)
	}

	// attributes remain, so a match is still visible
	if !strings.Contains(out, "\x1b[1;4m") {
		t.Errorf("without colour a match is still bold and underlined")
	}
}

func TestColorByDefault(t *testing.T) {
	t.Setenv("NO_COLOR", "")

	d := newDrive(t, 140, 30)
	d.typ("db")

	if !strings.Contains(d.m.View().Content, "\x1b[1;4;31m") {
		t.Errorf("matches should be red by default")
	}
}

func TestNoFixedColors(t *testing.T) {
	d := newDrive(t, 140, 30)
	d.typ("db")

	out := d.m.View().Content
	for _, bad := range []string{"38;2;", "48;2;", "38;5;", "48;5;", ";40m", "[40m", "[107m", "[47m"} {
		if strings.Contains(out, bad) {
			t.Errorf("fixed colour %q in the output", bad)
		}
	}
}

func TestMouse(t *testing.T) {
	d := newDrive(t, 140, 30)
	l := d.m.layout()

	// rows are bottom-aligned: with 6 rows the last one is on the last line
	// of the list area
	d.send(tea.MouseClickMsg{X: 5, Y: l.listH - 1, Button: tea.MouseLeft})
	if d.m.cur != 5 {
		t.Errorf("click on the last line: row %d, want 5", d.m.cur)
	}

	d.send(tea.MouseClickMsg{X: 5, Y: l.listH - 3, Button: tea.MouseLeft})
	if d.m.cur != 3 {
		t.Errorf("click two lines above: row %d, want 3", d.m.cur)
	}

	// the header and the blank space above the table select nothing
	d.send(tea.MouseClickMsg{X: 5, Y: l.listH - 7, Button: tea.MouseLeft})
	d.send(tea.MouseClickMsg{X: 5, Y: 0, Button: tea.MouseLeft})
	if d.m.cur != 3 {
		t.Errorf("a click outside the rows moved the selection to %d", d.m.cur)
	}

	// a click on the details pane selects nothing
	d.send(tea.MouseClickMsg{X: l.detX + 3, Y: 4, Button: tea.MouseLeft})
	if d.m.cur != 3 {
		t.Errorf("click in the details moved the selection to %d", d.m.cur)
	}
}

func TestWheelScrollsThePaneUnderThePointer(t *testing.T) {
	d := newDrive(t, 140, 12)
	l := d.m.layout()

	d.send(tea.MouseWheelMsg{X: l.detX + 3, Y: 4, Button: tea.MouseWheelDown})
	cur := d.m.cur
	if d.m.dOff != 1 || d.m.cur != 5 {
		t.Errorf("wheel over the details: dOff %d, selection %d", d.m.dOff, d.m.cur)
	}

	d.send(tea.MouseWheelMsg{X: l.detX + 3, Y: 4, Button: tea.MouseWheelUp})
	if d.m.dOff != 0 || d.m.cur != cur {
		t.Errorf("wheel up over the details: dOff %d, selection %d", d.m.dOff, d.m.cur)
	}

	// over the table the view scrolls and the selection stays
	d = newDrive(t, 140, 7) // 4 table rows of 6
	if d.m.off != 2 {
		t.Fatalf("offset %d", d.m.off)
	}

	d.send(tea.MouseWheelMsg{X: 3, Y: 3, Button: tea.MouseWheelUp})
	if d.m.off != 1 || d.m.cur != 5 {
		t.Errorf("wheel up over the table: offset %d selection %d", d.m.off, d.m.cur)
	}
}

func TestEveryTinySizeIsSafe(t *testing.T) {
	for w := 0; w <= 40; w++ {
		for h := 0; h <= 12; h++ {
			d := newDrive(t, w, h)
			d.typ("pay")
			d.press("up", "pgdown", "shift+down", "ctrl+d")
			d.send(tea.MouseClickMsg{X: w / 2, Y: h / 2, Button: tea.MouseLeft})

			out := d.plain()
			if w <= 0 || h <= 0 {
				continue
			}

			lines := strings.Split(out, "\n")
			if len(lines) != h {
				t.Fatalf("%dx%d: %d lines", w, h, len(lines))
			}
			for i, l := range lines {
				if got := ansi.StringWidth(l); got != w {
					t.Fatalf("%dx%d: line %d is %d wide: %q", w, h, i, got, l)
				}
			}
		}
	}
}

func TestEveryNormalSizeFits(t *testing.T) {
	for _, s := range [][2]int{{200, 50}, {140, 30}, {120, 24}, {100, 20}, {99, 40}, {80, 24}, {60, 16}, {50, 10}} {
		d := newDrive(t, s[0], s[1])
		d.typ("web")

		lines := strings.Split(d.plain(), "\n")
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

func TestInputEditing(t *testing.T) {
	d := newDrive(t, 140, 30)
	d.typ("abc")
	d.press("backspace")

	if v := d.m.input.Value(); v != "ab" {
		t.Errorf("filter = %q after backspace", v)
	}

	d.send(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if v := d.m.input.Value(); v != "" {
		t.Errorf("filter = %q after ctrl+w", v)
	}
}

func TestCursorIsOnTheFilterLine(t *testing.T) {
	d := newDrive(t, 140, 30)
	d.typ("db")

	c := d.m.View().Cursor
	if c == nil || c.Y != d.m.layout().filterY || c.X != 4 {
		t.Errorf("cursor = %+v, want the filter line, after the text", c)
	}
}

// findColor returns the first SGR sequence that sets a colour.
func findColor(out string) (string, bool) {
	for _, seq := range sgrRe.FindAllString(out, -1) {
		for _, p := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(seq, "\x1b["), "m"), ";") {
			n, _ := strconv.Atoi(p)
			if (n >= 30 && n <= 38) || (n >= 40 && n <= 48) || (n >= 90 && n <= 97) || (n >= 100 && n <= 107) {
				return seq, true
			}
		}
	}

	return "", false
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

func TestRenderWide(t *testing.T) {
	d := newDrive(t, 140, 30)
	d.typ("payments")
	golden(t, "wide-filtered", d.plain())
}

func TestRenderWideUnfiltered(t *testing.T) {
	d := newDrive(t, 140, 30)
	golden(t, "wide", d.plain())
}

func TestRenderNarrow(t *testing.T) {
	d := newDrive(t, 80, 24)
	d.typ("payments")
	golden(t, "narrow-filtered", d.plain())
}

func TestRenderNoDetails(t *testing.T) {
	d := newDrive(t, 70, 10)
	d.typ("db")
	golden(t, "short-filtered", d.plain())
}

func TestRenderTiny(t *testing.T) {
	d := newDrive(t, 24, 5)
	d.typ("db")
	golden(t, "tiny", d.plain())
}

func TestRenderNoMatch(t *testing.T) {
	d := newDrive(t, 60, 8)
	d.typ("zzzzzzzz")
	golden(t, "no-match", d.plain())
}

// TestProgram runs the real Bubble Tea loop against pipes, so key decoding,
// the quit command and the final model are exercised together.
func TestProgram(t *testing.T) {
	run := func(input string) Model {
		t.Helper()

		var out bytes.Buffer
		p := tea.NewProgram(newModel(fixtureColumns(), fixtureItems()),
			tea.WithInput(strings.NewReader(input)),
			tea.WithOutput(&out),
			tea.WithWindowSize(100, 24),
			tea.WithoutSignalHandler(),
		)

		final, err := p.Run()
		if err != nil {
			t.Fatal(err)
		}

		return final.(Model)
	}

	if m := run("db\r"); m.chosen < 0 || !strings.HasPrefix(m.items[m.chosen].Cells[0], "db-") {
		t.Errorf("typing db then Enter chose %d", m.chosen)
	}

	if m := run("\x1b[A\r"); m.chosen != 1 {
		t.Errorf("up then Enter chose %d, want 1", m.chosen)
	}

	// Ctrl+P, Ctrl+K and Ctrl+N, Ctrl+J as terminals send them
	if m := run("\x10\r"); m.chosen != 1 {
		t.Errorf("ctrl+p then Enter chose %d, want 1", m.chosen)
	}

	if m := run("\x0b\r"); m.chosen != 1 {
		t.Errorf("ctrl+k then Enter chose %d, want 1", m.chosen)
	}

	if m := run("\x0e\x0e\r"); m.chosen != 4 {
		t.Errorf("ctrl+n twice then Enter chose %d, want 4", m.chosen)
	}

	if m := run("\n\n\r"); m.chosen != 4 {
		t.Errorf("ctrl+j twice then Enter chose %d, want 4", m.chosen)
	}

	if m := run("\x03"); m.chosen != -1 {
		t.Errorf("ctrl+c chose %d, want nothing", m.chosen)
	}

	if m := run("\x1b"); m.chosen != -1 {
		t.Errorf("esc chose %d, want nothing", m.chosen)
	}
}
