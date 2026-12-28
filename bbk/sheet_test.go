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
