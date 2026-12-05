package picker

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func caseItems() []Item {
	mk := func(name string) Item {
		return Item{Title: name, Cells: []string{name, "10.0.0.1", "i-" + name, "t3.micro", "eu-west-1a"}}
	}

	return []Item{mk("Prod-DB"), mk("staging-web")}
}

func newCaseDrive(t *testing.T) *drive {
	t.Helper()

	d := &drive{t: t, m: newModel(fixtureColumns(), caseItems())}
	d.send(tea.WindowSizeMsg{Width: 140, Height: 30})

	return d
}

func TestFilterIgnoresCase(t *testing.T) {
	for _, filter := range []string{"prod", "Prod", "PROD", "db", "DB", "pRoD-dB"} {
		d := newCaseDrive(t)
		d.typ(filter)

		if got := d.matched(); len(got) != 1 || got[0] != "Prod-DB" {
			t.Errorf("filter %q matched %v, want [Prod-DB]", filter, got)
		}
	}
}

func TestCaseFoldKeepsHighlightPositions(t *testing.T) {
	d := newCaseDrive(t)
	d.typ("DB")

	if len(d.m.rows) != 1 {
		t.Fatalf("rows = %d", len(d.m.rows))
	}

	// Prod-DB is the first cell piece, so piece offsets are runes of the name
	want := map[int][]int{0: {5, 6}}
	if got := d.m.rows[0].hits; !reflect.DeepEqual(got, want) {
		t.Errorf("hits = %v, want %v", got, want)
	}
}

func TestTheInputKeepsWhatWasTyped(t *testing.T) {
	d := newCaseDrive(t)
	d.typ("DB")

	if got := d.m.input.Value(); got != "DB" {
		t.Errorf("input = %q, want DB", got)
	}
}

func TestFoldIsRuneForRune(t *testing.T) {
	for _, s := range []string{"DB", "Ünï", "İI", "ǅ", "ẞ"} {
		if a, b := len([]rune(s)), len([]rune(foldCase(s))); a != b {
			t.Errorf("%q has %d runes, folded %d", s, a, b)
		}
	}
}
