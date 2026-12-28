package bbk

import (
	"testing"
	"testing/fstest"
)

func TestCheckPrerequisites(t *testing.T) {
	sheets := fstest.MapFS{
		"objects/sheet.lit":       {Data: []byte("<!--yaml\nname: objects\n-->\n")},
		"ordered_pairs/sheet.lit": {Data: []byte("<!--yaml\nname: ordered_pairs\n-->\n")},
		"sets/sheet.lit":          {Data: []byte("<!--yaml\nname: sets\nneeds: [objects]\n-->\n")},
		"relations/sheet.lit":     {Data: []byte("<!--yaml\nname: relations\nneeds: [sets, ordered_pairs, objects]\n-->\n")},
	}
	ss, err := ParseSheetSet(sheets)
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.CheckPrerequisites(); err != nil {
		t.Fatal(err)
	}

	delete(ss.Sheets, "objects")
	delete(ss.Sheets, "ordered_pairs")
	const want = `relations/sheet.lit: missing prerequisite "ordered_pairs"
relations/sheet.lit: missing prerequisite "objects"
sets/sheet.lit: missing prerequisite "objects"`
	if err := ss.CheckPrerequisites(); err == nil || err.Error() != want {
		t.Fatalf("CheckPrerequisites() = %v, want %s", err, want)
	}
}

func TestDuplicatePrerequisites(t *testing.T) {
	ss := &SheetSet{Sheets: map[string]*Sheet{
		"objects":   {},
		"sets":      {Config: SheetConfig{Needs: []string{"objects", "objects"}}},
		"relations": {Config: SheetConfig{Needs: []string{"objects", "sets", "objects", "objects", "sets"}}},
	}}
	const want = `relations/sheet.lit: duplicate prerequisite "objects"
relations/sheet.lit: duplicate prerequisite "sets"
sets/sheet.lit: duplicate prerequisite "objects"`
	if err := ss.CheckPrerequisites(); err == nil || err.Error() != want {
		t.Fatalf("CheckPrerequisites() = %v, want %s", err, want)
	}
}

func TestDuplicateMissingAndCircularPrerequisites(t *testing.T) {
	ss := &SheetSet{Sheets: map[string]*Sheet{
		"a": {Config: SheetConfig{Needs: []string{"missing", "missing", "a", "a"}}},
	}}
	const want = `a/sheet.lit: missing prerequisite "missing"
a/sheet.lit: duplicate prerequisite "missing"
a/sheet.lit: duplicate prerequisite "a"
circular prerequisite: a -> a`
	if err := ss.CheckPrerequisites(); err == nil || err.Error() != want {
		t.Fatalf("CheckPrerequisites() = %v, want %s", err, want)
	}
}

func TestCircularPrerequisites(t *testing.T) {
	ss := &SheetSet{Sheets: map[string]*Sheet{
		"area_measure":      {Config: SheetConfig{Needs: []string{"length_measure"}}},
		"length_measure":    {Config: SheetConfig{Needs: []string{"measures"}}},
		"measures":          {Config: SheetConfig{Needs: []string{"length_measure"}}},
		"convex_real_cones": {Config: SheetConfig{Needs: []string{"convex_real_cones"}}},
	}}
	const want = `circular prerequisite: length_measure -> measures -> length_measure
circular prerequisite: convex_real_cones -> convex_real_cones`
	if err := ss.CheckPrerequisites(); err == nil || err.Error() != want {
		t.Fatalf("CheckPrerequisites() = %v, want %s", err, want)
	}
}

func TestMissingAndCircularPrerequisites(t *testing.T) {
	ss := &SheetSet{Sheets: map[string]*Sheet{
		"a": {Config: SheetConfig{Needs: []string{"missing", "b"}}},
		"b": {Config: SheetConfig{Needs: []string{"c"}}},
		"c": {Config: SheetConfig{Needs: []string{"a"}}},
	}}
	const want = `a/sheet.lit: missing prerequisite "missing"
circular prerequisite: a -> b -> c -> a`
	if err := ss.CheckPrerequisites(); err == nil || err.Error() != want {
		t.Fatalf("CheckPrerequisites() = %v, want %s", err, want)
	}
}

func TestCheckCrossReferences(t *testing.T) {
	sheets := fstest.MapFS{
		"sets/sheet.lit": {Data: []byte(`<!--yaml
name: sets
-->
¶ ⦊
  ‖ See <a href="/sheets/ordered_pairs.html#Definition">Ordered Pairs</a>,
    <a href="./objects.html?view=old">Objects</a> and <a href="/sheets/objects.html">Objects</a>. ⦉
  ‖ <a href="#Notation">Notation</a> and <a href="/sheets/sets.html">Sets</a>. ⦉
⦉
<a href="https://example.org/sheets/other.html">External</a>
<a href="//example.org/sheets/other.html">External</a>
<a href="/about.html">About</a>
<code><a href="/sheets/example.html">Example</a></code>
<!-- <a href="/sheets/draft.html">Draft</a> -->
`)},
		"objects/sheet.lit":       {Data: []byte("<!--yaml\nname: objects\n-->\n")},
		"ordered_pairs/sheet.lit": {Data: []byte("<!--yaml\nname: ordered_pairs\n-->\n")},
		"relations/sheet.lit":     {Data: []byte("<!--yaml\nname: relations\n-->\n<a href='/sheets/ordered_pairs.html'>Ordered Pairs</a>")},
	}
	ss, err := ParseSheetSet(sheets)
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.CheckCrossReferences(); err != nil {
		t.Fatal(err)
	}

	delete(ss.Sheets, "objects")
	delete(ss.Sheets, "ordered_pairs")
	const want = `relations/sheet.lit: broken cross-reference "ordered_pairs"
sets/sheet.lit: broken cross-reference "objects"
sets/sheet.lit: broken cross-reference "ordered_pairs"`
	if err := ss.CheckCrossReferences(); err == nil || err.Error() != want {
		t.Fatalf("CheckCrossReferences() = %v, want %s", err, want)
	}
}

func TestBrokenCrossReferencePaths(t *testing.T) {
	ss, err := ParseSheetSet(fstest.MapFS{
		"uniform_densities/sheet.lit": {Data: []byte(`<!--yaml
name: uniform_densities
-->
<a href='sheets/uniform_densities.html'>Uniform Densities</a>
<a href='/sheets/uniform%20densities.html'>Uniform Densities</a>
`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	const want = `uniform_densities/sheet.lit: broken cross-reference "sheets/uniform_densities"
uniform_densities/sheet.lit: broken cross-reference "uniform densities"`
	if err := ss.CheckCrossReferences(); err == nil || err.Error() != want {
		t.Fatalf("CheckCrossReferences() = %v, want %s", err, want)
	}
}
