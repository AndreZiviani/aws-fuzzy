package picker

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// noiseItems are instances whose only link to a short filter is an opaque
// identifier: the letters "db" occur in the AMI and the subnet of the first
// one and nowhere else that is searched.
func noiseItems() []Item {
	mk := func(name, ami, subnet, state string) Item {
		return Item{
			Title: name,
			Cells: []string{name, "10.0.0.1", "i-" + name, "t3.micro", "eu-west-1a"},
			Groups: []Group{
				{Name: "Identity", Fields: []Field{
					{Key: "State", Value: state, NoSearch: true},
					{Key: "AMI", Value: ami, IDPrefixes: []string{"ami-"}},
				}},
				{Name: "Network", Fields: []Field{
					{Key: "Subnet", Value: subnet, IDPrefixes: []string{"subnet-", "sn-"}},
					{Key: "Public IP", Value: "203.0.113.7"},
				}},
				{Name: "Security groups", Fields: []Field{
					{Key: "sg-00000001", Value: "default", KeyValue: true, IDPrefixes: []string{"sg-"}, Hint: "sg default"},
				}},
				{Name: "Tags", Fields: []Field{
					{Key: "Team", Value: "payments", KeyValue: true, Hint: "tag Team=payments"},
				}},
			},
		}
	}

	return []Item{
		mk("web-alpha", "ami-0adb0fedc", "subnet-00db0001", "running"),
		mk("web-beta", "ami-0123456789", "subnet-00000002", "stopped"),
	}
}

func newNoiseDrive(t *testing.T) *drive {
	t.Helper()

	d := &drive{t: t, m: newModel(fixtureColumns(), noiseItems())}
	d.send(tea.WindowSizeMsg{Width: 140, Height: 30})

	return d
}

func (d *drive) matched() []string {
	var out []string
	for _, r := range d.m.rows {
		out = append(out, d.m.items[r.item].Title)
	}

	return out
}

func TestShortFilterDoesNotMatchInsideOpaqueIDs(t *testing.T) {
	d := newNoiseDrive(t)
	d.typ("db")

	if got := d.matched(); len(got) != 0 {
		t.Errorf("db matched %v only through an AMI or subnet id", got)
	}
}

func TestDisplayOnlyFieldsAreNotSearched(t *testing.T) {
	d := newNoiseDrive(t)
	d.typ("stopped")

	if got := d.matched(); len(got) != 0 {
		t.Errorf("a display only field matched %v", got)
	}
}

func TestIDFieldIsSearchedWhenTheFilterStartsLikeIt(t *testing.T) {
	d := newNoiseDrive(t)
	d.typ("ami-0adb")

	if got := d.matched(); len(got) != 1 || got[0] != "web-alpha" {
		t.Fatalf("matched %v, want only web-alpha", got)
	}

	if !strings.Contains(d.plain(), "ami ami-0adb0fedc") {
		t.Errorf("no hint for the AMI match:\n%s", d.plain())
	}

	// the details pane highlights the matched letters as before
	if !strings.Contains(d.m.View().Content, "\x1b[1;4;31mami-0adb") {
		t.Errorf("the AMI match is not highlighted in the details")
	}

	// other identifiers stay locked while only the AMI prefix was typed
	d = newNoiseDrive(t)
	d.typ("ami-00db")

	for _, r := range d.m.rows {
		if h := d.m.hintsOf(r, 3); len(h) != 0 && strings.HasPrefix(h[0], "subnet") {
			t.Errorf("subnet matched under an ami- filter: %v", h)
		}
	}

	d = newNoiseDrive(t)
	d.typ("subnet-00db")

	if got := d.matched(); len(got) != 1 || got[0] != "web-alpha" {
		t.Errorf("subnet filter matched %v", got)
	}
}

func TestIDPrefixIsComparedIgnoringCase(t *testing.T) {
	// The matcher does not match an upper case filter at all (it does not
	// fold the pattern), so the prefix rule is checked on its own.
	m := newNoiseDrive(t).m

	if got := m.unlockedBy("db AMI-0ADB"); len(got) != 1 || got[0] != "ami-" {
		t.Errorf("unlocked %v, want [ami-]", got)
	}

	if got := m.unlockedBy("db ami"); len(got) != 0 {
		t.Errorf("a partial prefix unlocked %v", got)
	}
}

func TestAnyTermOfTheFilterMayUnlockAField(t *testing.T) {
	d := newNoiseDrive(t)
	d.typ("payments sn-00db")

	if got := d.matched(); len(got) != 1 || got[0] != "web-alpha" {
		t.Errorf("matched %v, want only web-alpha", got)
	}
}

func TestLockedIDDoesNotHideItsKeyValueName(t *testing.T) {
	d := newNoiseDrive(t)
	d.typ("default")

	if got := d.matched(); len(got) != 2 {
		t.Fatalf("security group name matched %v", got)
	}

	if !strings.Contains(d.plain(), "sg default") {
		t.Errorf("no hint for the group name:\n%s", d.plain())
	}

	// the group id is searched only once the filter starts like one
	d = newNoiseDrive(t)
	d.typ("0000001")

	if got := d.matched(); len(got) != 0 {
		t.Errorf("a bare group id fragment matched %v", got)
	}

	d = newNoiseDrive(t)
	d.typ("sg-0000001")

	if got := d.matched(); len(got) != 2 {
		t.Errorf("sg- filter matched %v", got)
	}
}

func TestTagsAndPublicIPAreAlwaysSearched(t *testing.T) {
	d := newNoiseDrive(t)
	d.typ("payments")

	if got := d.matched(); len(got) != 2 || !strings.Contains(d.plain(), "tag Team=payments") {
		t.Errorf("tag filter matched %v:\n%s", got, d.plain())
	}

	d = newNoiseDrive(t)
	d.typ("203.0.113")

	if got := d.matched(); len(got) != 2 || !strings.Contains(d.plain(), "public ip 203.0.113.7") {
		t.Errorf("public ip filter matched %v:\n%s", got, d.plain())
	}
}

func TestEditingOutOfAnIDPrefixLocksTheFieldAgain(t *testing.T) {
	d := newNoiseDrive(t)
	d.typ("ami-0adb")

	if len(d.matched()) != 1 {
		t.Fatalf("matched %v", d.matched())
	}

	d.press("ctrl+u")
	d.typ("0adb")

	if got := d.matched(); len(got) != 0 {
		t.Errorf("0adb matched %v after the prefix was removed", got)
	}
}
