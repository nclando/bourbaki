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
