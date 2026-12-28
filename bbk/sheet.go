package bbk

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/nlandolfi/lit"
	"gopkg.in/yaml.v3"
)

func (s *Sheet) LitHTML() string {
	var b bytes.Buffer
	lit.WriteHTML(&b, s.LitNode, &lit.WriteOpts{Prefix: "", Indent: " "})
	return b.String()
}

// AllNeeds returns each prerequisite once, before any sheet that needs it.
// Among ready sheets, the lexicographically first name wins.
// It returns an empty slice for a sheet with no prerequisites and nil
// if a reachable prerequisite is missing or part of a cycle.
func AllNeeds(sheet *Sheet, ss *SheetSet) []string {
	// Build reverse edges for just the prerequisites reachable from sheet.
	remaining := make(map[string]int)
	dependents := make(map[string][]string)
	todo := slices.Clone(sheet.Config.Needs)
	for len(todo) > 0 {
		name := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if _, seen := remaining[name]; seen {
			continue
		}
		s := ss.Sheets[name]
		if s == nil {
			return nil
		}
		remaining[name] = len(s.Config.Needs)
		for _, need := range s.Config.Needs {
			dependents[need] = append(dependents[need], name)
			todo = append(todo, need)
		}
	}

	// Kahn's algorithm: a sheet is ready once all its prerequisites are emitted.
	var ready []string
	for name, count := range remaining {
		if count == 0 {
			ready = append(ready, name)
		}
	}
	slices.Sort(ready)
	order := make([]string, 0, len(remaining))
	for len(ready) > 0 {
		name := ready[0]
		ready = ready[1:]
		order = append(order, name)
		for _, dependent := range dependents[name] {
			remaining[dependent]--
			if remaining[dependent] == 0 {
				i, _ := slices.BinarySearch(ready, dependent)
				ready = slices.Insert(ready, i, dependent)
			}
		}
	}
	if len(order) != len(remaining) {
		return nil // cycle
	}
	return order
}

func MacrosOrEmpty(sheet *Sheet) string {
	for c := sheet.LitNode.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == lit.CommentNode && len(c.Data) > 5 && c.Data[:6] == "macros" {
			return strings.TrimSpace(c.Data[strings.Index(c.Data, "\n"):])
		}
	}
	return ""
}

type SheetConfig struct {
	Name      string   `yaml:"name"`
	Needs     []string `yaml:"needs,omitempty"`
	Refs      []string `yaml:"refs,omitempty"`
	Wikipedia string   `yaml:"wikipedia,omitempty"`
}

// ValidateSheetName rejects missing and whitespace-only sheet names.
func ValidateSheetName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("sheet name must not be empty")
	}
	return nil
}

type Sheet struct {
	Config SheetConfig
	// this lit node has its yaml sripped
	LitNode *lit.Node
}

type SheetDir struct {
	Sheet         *Sheet
	MacrosTexFile string
}

func parseSheetFile(dir fs.FS, filename string) (*Sheet, error) {
	sf, err := dir.Open(filename)
	if err != nil {
		return nil, err
	}
	s, err := ParseSheet(sf)
	closeErr := sf.Close()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}
	return s, closeErr
}

func ParseSheetDir(dir fs.FS) (*SheetDir, error) {
	var sd SheetDir
	s, err := parseSheetFile(dir, "sheet.lit")
	if err != nil {
		return nil, err
	}
	sd.Sheet = s

	mf, err := dir.Open("macros.tex")
	if err != nil {
		return nil, err
	}
	bs, err := io.ReadAll(mf)
	if err != nil {
		return nil, err
	}
	sd.MacrosTexFile = string(bs)
	if err := mf.Close(); err != nil {
		return nil, err
	}
	return &sd, nil
}

func WriteSheet(w io.Writer, s *Sheet) error {
	if err := ValidateSheetName(s.Config.Name); err != nil {
		return err
	}
	header, err := yaml.Marshal(s.Config)
	if err != nil {
		return err
	}

	// hack TODO fix - NCL 2/25/2023; brittle to how lit does it
	if _, err := fmt.Fprintf(w, "<!--yaml\n%s-->\n\n", header); err != nil {
		return err
	}

	if err := lit.WriteLit(w, s.LitNode, lit.DefaultWriteOpts); err != nil {
		return fmt.Errorf("fmt.Fprintf: %w", err)
	}

	return nil
}

func OverwriteSheetDir(dir string, sd *SheetDir) error {
	// Check before creating the directory or truncating any files.
	if err := ValidateSheetName(sd.Sheet.Config.Name); err != nil {
		return err
	}

	// ensure the dir exists
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		err := os.Mkdir(dir, os.ModePerm)
		if err != nil {
			return fmt.Errorf("os.Mkdir error: %w", err)
		}
	} // handle error?

	// write the Makefile
	tmpl := template.Must(template.New("").Parse(MakefileTemplate))
	f, err := os.Create(path.Join(dir, "Makefile"))
	if err != nil {
		return fmt.Errorf("os.Create: %w", err)
	}
	if err := tmpl.Execute(f, sd.Sheet); err != nil {
		return fmt.Errorf("tmpl.Execute: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("file.Close: %w", err)
	}

	// write the macros.tex file
	f, err = os.Create(path.Join(dir, "macros.tex"))
	if err != nil {
		return fmt.Errorf("os.Create: %w", err)
	}
	if _, err := f.Write([]byte(sd.MacrosTexFile)); err != nil {
		return fmt.Errorf("fmt.Fprintf: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("file.Close: %w", err)
	}

	// write the sheet lit file
	f, err = os.Create(path.Join(dir, "sheet.lit"))
	if err != nil {
		return fmt.Errorf("os.Create: %w", err)
	}
	if err := WriteSheet(f, sd.Sheet); err != nil {
		return fmt.Errorf("WriteSheet: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("file.Close: %w", err)
	}

	return nil
}

// Use ParseSheet to parse a sheet.lit file
func ParseSheet(r io.Reader) (*Sheet, error) {
	bs, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	n, err := lit.ParseLit(string(bs))
	if err != nil {
		return nil, err
	}
	s := &Sheet{
		LitNode: n,
	}

	if n.FirstChild == nil || n.FirstChild.Type != lit.YAMLNode {
		return nil, fmt.Errorf("first node should be yaml")
	}
	if err := yaml.Unmarshal([]byte(n.FirstChild.Data), &s.Config); err != nil {
		return nil, err
	}
	if err := ValidateSheetName(s.Config.Name); err != nil {
		return nil, err
	}

	// easier to think about not have the data in two places
	n.RemoveChild(n.FirstChild)

	return s, nil
}

var termsRegex = regexp.MustCompile("❬([^❭]*?)❭")

func ParseTerms(s *Sheet) ([]string, error) {
	// hack for now
	var b bytes.Buffer
	if err := lit.WriteLit(&b, s.LitNode, &lit.WriteOpts{Prefix: "", Indent: ""}); err != nil {
		return nil, err
	}
	matches := termsRegex.FindAllStringSubmatch(b.String(), -1) // Find all matches in text

	var out []string = make([]string, 0, len(matches))

	for _, match := range matches {
		// nonsense for hack, later this should all use lit's tokenization
		unclean := strings.Replace(match[1], "\n", " ", -1)

		pieces := strings.Split(unclean, " ")
		for i, p := range pieces {
			pieces[i] = strings.TrimSpace(p)
		}

		out = append(out, strings.Join(pieces, " ")) //  the matched text (capturing group 1)
	}
	return out, nil
}

type SheetSet struct {
	Sheets map[string]*Sheet
}

// CheckPrerequisites reports missing, duplicate, circular, and redundant prerequisites.
func (ss *SheetSet) CheckPrerequisites() error {
	var problems []error
	names := slices.Sorted(maps.Keys(ss.Sheets))

	// Visit each dependency once, preserving the order in the sheet's needs list.
	uniqueNeeds := make(map[string][]string)
	for _, name := range names {
		counts := make(map[string]int)
		for _, need := range ss.Sheets[name].Config.Needs {
			counts[need]++
			switch counts[need] {
			case 1:
				uniqueNeeds[name] = append(uniqueNeeds[name], need)
				if _, ok := ss.Sheets[need]; !ok {
					problems = append(problems, fmt.Errorf("%s/sheet.lit: missing prerequisite %q", name, need))
				}
			case 2:
				problems = append(problems, fmt.Errorf("%s/sheet.lit: duplicate prerequisite %q", name, need))
			}
		}
	}

	// Only a return to the current path closes a cycle. A completed sheet
	// can safely be shared by several branches of the prerequisite graph.
	var path, order []string
	active := make(map[string]int)
	done := make(map[string]bool)
	var visit func(string)
	visit = func(name string) {
		if done[name] || ss.Sheets[name] == nil {
			return
		}
		if i, ok := active[name]; ok {
			problems = append(problems, fmt.Errorf("circular prerequisite: %s -> %s", strings.Join(path[i:], " -> "), name))
			return
		}
		active[name] = len(path)
		path = append(path, name)
		for _, need := range uniqueNeeds[name] {
			visit(need)
		}
		path = path[:len(path)-1]
		delete(active, name)
		done[name] = true
		order = append(order, name) // prerequisites before dependents
	}
	for _, name := range names {
		visit(name)
	}
	// Only suggest removals once the prerequisite graph is valid.
	if len(problems) > 0 {
		return errors.Join(problems...)
	}
	return checkRedundantPrerequisites(uniqueNeeds, names, order)
}

func checkRedundantPrerequisites(needs map[string][]string, names, order []string) error {
	// Keep a shortest path to each reachable prerequisite. Skip redundant
	// edges so the reported paths still work after all the suggested removals.
	type step struct {
		next   string
		length int
	}
	paths := make(map[string]map[string]step)
	for _, name := range order {
		paths[name] = make(map[string]step)
		for _, need := range needs[name] {
			redundant := slices.ContainsFunc(needs[name], func(other string) bool {
				_, reachable := paths[other][need]
				return reachable
			})
			if redundant {
				continue
			}
			paths[name][need] = step{need, 1}
			for target, via := range paths[need] {
				if best, ok := paths[name][target]; !ok || via.length+1 < best.length {
					paths[name][target] = step{need, via.length + 1}
				}
			}
		}
	}

	// Report in sheet name and declaration order, like the other checks.
	var problems []error
	for _, name := range names {
		for _, need := range needs[name] {
			if paths[name][need].length == 1 {
				continue
			}
			path := []string{name}
			for at := name; at != need; {
				at = paths[at][need].next
				path = append(path, at)
			}
			problems = append(problems, fmt.Errorf("%s/sheet.lit: redundant prerequisite %q (%s)", name, need, strings.Join(path, " -> ")))
		}
	}
	return errors.Join(problems...)
}

// CheckCrossReferences checks Lit links against all sheets, including those
// outside the referring sheet's prerequisites.
func (ss *SheetSet) CheckCrossReferences() error {
	var problems []error
	for _, name := range slices.Sorted(maps.Keys(ss.Sheets)) {
		for _, target := range sheetReferences(ss.Sheets[name].LitNode) {
			if _, ok := ss.Sheets[target]; !ok {
				problems = append(problems, fmt.Errorf("%s/sheet.lit: broken cross-reference %q", name, target))
			}
		}
	}
	return errors.Join(problems...)
}

// The site publishes every sheet at /sheets/<name>.html. Resolve relative
// links from that directory and check the path independently of any fragment.
func sheetLinkTarget(href string) (string, bool) {
	base := url.URL{Path: "/sheets/"}
	u, err := base.Parse(strings.TrimSpace(href))
	if err != nil || u.IsAbs() || u.Host != "" {
		return "", false
	}
	p, ok := strings.CutPrefix(u.Path, "/sheets/")
	if !ok {
		return "", false
	}
	return strings.CutSuffix(p, ".html")
}

func sheetReferences(root *lit.Node) []string {
	refs := make(map[string]bool)
	var visit func(*lit.Node)
	visit = func(n *lit.Node) {
		if n == nil {
			return
		}
		switch n.Type {
		case lit.CommentNode, lit.CodeNode, lit.PreNode:
			return
		case lit.LinkNode:
			for _, attr := range n.Attr {
				if attr.Key != "href" {
					continue
				}
				if target, ok := sheetLinkTarget(attr.Val); ok {
					refs[target] = true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(root)
	return slices.Sorted(maps.Keys(refs))
}

type SheetsDir struct {
	Sheets map[string]*SheetDir
}

// Use ParseSheets to parse all the sheet directories in dir.
func ParseSheets(dir fs.FS) (*SheetsDir, error) {
	var ss SheetsDir
	ss.Sheets = make(map[string]*SheetDir)

	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		return nil, err
	}

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sdfs, err := fs.Sub(dir, e.Name())
		if err != nil {
			return nil, err
		}
		sd, err := ParseSheetDir(sdfs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if sd.Sheet.Config.Name != e.Name() {
			return nil, fmt.Errorf("sheet name: %q doesn't match dir name: %q", sd.Sheet.Config.Name, e.Name())

		}
		if _, ok := ss.Sheets[sd.Sheet.Config.Name]; ok {
			return nil, fmt.Errorf("duplicate sheet name: %q on dir: %q", sd.Sheet.Config.Name, e.Name())
		}

		ss.Sheets[sd.Sheet.Config.Name] = sd
	}
	return &ss, nil
}

// Use ParseSheetSet to parse all the sheet directories in dir.
func ParseSheetSet(dir fs.FS) (*SheetSet, error) {
	var ss SheetSet
	ss.Sheets = make(map[string]*Sheet)

	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		return nil, err
	}

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}

		s, err := parseSheetFile(dir, path.Join(e.Name(), "sheet.lit"))
		if err != nil {
			return nil, err
		}
		if s.Config.Name != e.Name() {
			return nil, fmt.Errorf("sheet name: %q doesn't match dir name: %q", s.Config.Name, e.Name())

		}
		if _, ok := ss.Sheets[s.Config.Name]; ok {
			return nil, fmt.Errorf("duplicate sheet name: %q on dir: %q", s.Config.Name, e.Name())
		}
		ss.Sheets[s.Config.Name] = s
	}
	return &ss, nil
}

func Terms(s string) []string {
	original := s
	ts := make([]string, 0)
	for {
		i := strings.Index(s, "\\ct{")
		if i == -1 {
			break
		}
		s = s[i+4:]
		j := strings.Index(s, "}")
		ts = append(ts, s[:j])
	}
	s = original
	for {
		i := strings.Index(s, "\\t{")
		if i == -1 {
			break
		}
		s = s[i+3:]
		j := strings.Index(s, "}")
		ts = append(ts, s[:j])
	}
	return ts
}
