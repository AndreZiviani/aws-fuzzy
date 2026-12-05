package picker

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// seg is one piece of an item inside its search text. Pieces are separated by
// a single space, so a position reported by the matcher maps back to exactly
// one piece.
type seg struct {
	start, end int // rune offsets, end exclusive

	cell int // column index when the piece is a table cell, else -1

	group, field int  // set when the piece comes from a details field
	keyValue     bool // the piece is "key=value"
	keyLen       int  // runes in the key, when keyValue
	hint         string
}

// index is the search text of one item and how it splits into pieces.
type index struct {
	text      string
	segs      []seg
	cellSeg   []int          // column -> piece, -1 when the cell is empty
	fieldSeg  map[[2]int]int // (group, field) -> piece
	cellTitle []string
}

// foldCase lower-cases s one rune for one rune.
func foldCase(s string) string { return strings.Map(unicode.ToLower, s) }

// clean makes s fit on one line: control characters become spaces.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

// unlocked reports whether one of the prefixes is in the set of prefixes the
// current filter starts.
func unlocked(prefixes []string, active map[string]bool) bool {
	for _, p := range prefixes {
		if active[strings.ToLower(p)] {
			return true
		}
	}

	return false
}

// buildIndex lays the item out as search text: the cells first, in column
// order, then the details fields that are not a copy of a cell and that take
// part in the search. Identifiers (Field.IDPrefixes) are left out unless one
// of their prefixes is in active.
func buildIndex(cols []Column, it Item, active map[string]bool) index {
	ix := index{
		cellSeg:  make([]int, len(cols)),
		fieldSeg: map[[2]int]int{},
	}

	var b strings.Builder
	pos := 0

	add := func(text string, s seg) int {
		if text == "" {
			return -1
		}
		if pos > 0 {
			b.WriteByte(' ')
			pos++
		}
		n := utf8.RuneCountInString(text)
		s.start, s.end = pos, pos+n
		b.WriteString(text)
		pos += n
		ix.segs = append(ix.segs, s)

		return len(ix.segs) - 1
	}

	for i := range cols {
		cell := ""
		if i < len(it.Cells) {
			cell = clean(it.Cells[i])
		}
		ix.cellSeg[i] = add(cell, seg{cell: i, group: -1, field: -1})
		ix.cellTitle = append(ix.cellTitle, cols[i].Title)
	}

	for g, grp := range it.Groups {
		for f, fl := range grp.Fields {
			if fl.Col != "" || fl.NoSearch {
				continue
			}

			key, val := clean(fl.Key), clean(fl.Value)
			keyValue := fl.KeyValue

			if len(fl.IDPrefixes) > 0 && !unlocked(fl.IDPrefixes, active) {
				if !keyValue {
					continue
				}
				// the key is the identifier: only the value is searched
				keyValue = false
			}

			text, keyLen := val, 0
			if keyValue {
				text, keyLen = key+"="+val, utf8.RuneCountInString(key)
			}

			hint := fl.Hint
			if hint == "" {
				hint = strings.ToLower(key) + " " + val
			}

			if i := add(text, seg{cell: -1, group: g, field: f, keyValue: keyValue, keyLen: keyLen, hint: clean(hint)}); i >= 0 {
				ix.fieldSeg[[2]int{g, f}] = i
			}
		}
	}

	ix.text = b.String()

	return ix
}

// hits maps the positions the matcher reported to pieces: piece number to the
// rune offsets inside that piece.
func (ix index) hits(pos []int) map[int][]int {
	if len(pos) == 0 {
		return nil
	}

	sorted := append([]int(nil), pos...)
	sort.Ints(sorted)

	out := map[int][]int{}
	last := -1

	for _, p := range sorted {
		if p == last {
			continue
		}
		last = p

		i := sort.Search(len(ix.segs), func(i int) bool { return ix.segs[i].end > p })
		if i < len(ix.segs) && ix.segs[i].start <= p {
			out[i] = append(out[i], p-ix.segs[i].start)
		}
	}

	return out
}
