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

func AllNeeds(sheet *Sheet, ss *SheetSet) []string {
	an := make([]string, 0)
	needs := make([]string, len(sheet.Config.Needs))
	seen := map[string]bool{}
	copy(needs, sheet.Config.Needs)
	for len(needs) > 0 {
		n := needs[0]
		needs = needs[1:]
		if seen[n] {
			continue
		}
		seen[n] = true
		an = append(an, n)
		for _, nn := range ss.Sheets[n].Config.Needs {
			needs = append(needs, nn)
		}
	}

	// reverse in place
	// works?
	for i, j := 0, len(an)-1; i < j; i, j = i+1, j-1 {
		an[i], an[j] = an[j], an[i]
	}
	return an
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
	Name      string   `yaml:"name",omitempty`
	Needs     []string `yaml:"needs,omitempty"`
	Refs      []string `yaml:"refs,omitempty"`
	Wikipedia string   `yaml:"wikipedia,omitempty"`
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

func ParseSheetDir(dir fs.FS) (*SheetDir, error) {
	var sd SheetDir
	sf, err := dir.Open("sheet.lit")
	if err != nil {
		return nil, err
	}
	s, err := ParseSheet(sf)
	if err != nil {
		return nil, err
	}
	if err := sf.Close(); err != nil {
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

	if n.FirstChild.Type != lit.YAMLNode {
		return nil, fmt.Errorf("first node should be yaml")
	}
	if err := yaml.Unmarshal([]byte(n.FirstChild.Data), &s.Config); err != nil {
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

// CheckPrerequisites reports missing prerequisites and circular dependency paths.
func (ss *SheetSet) CheckPrerequisites() error {
	var problems []error
	names := slices.Sorted(maps.Keys(ss.Sheets))
	for _, name := range names {
		for _, need := range ss.Sheets[name].Config.Needs {
			if _, ok := ss.Sheets[need]; !ok {
				problems = append(problems, fmt.Errorf("%s/sheet.lit: missing prerequisite %q", name, need))
			}
		}
	}

	// Only a return to the current path closes a cycle. A completed sheet
	// can safely be shared by several branches of the prerequisite graph.
	var path []string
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
		for _, need := range ss.Sheets[name].Config.Needs {
			visit(need)
		}
		path = path[:len(path)-1]
		delete(active, name)
		done[name] = true
	}
	for _, name := range names {
		visit(name)
	}
	return errors.Join(problems...)
}

// CheckCrossReferences checks links against all sheets, including those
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

var sheetRef = regexp.MustCompile(`\\sheetref\s*\{([^{}]*)\}`)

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
		for c := n.FirstChild; c != nil; {
			if c.Type != lit.TokenNode {
				visit(c)
				c = c.NextSibling
				continue
			}
			// Lit splits a TeX command and its argument into adjacent tokens.
			var text strings.Builder
			for c != nil && c.Type == lit.TokenNode {
				if c.Token.Type != lit.OpaqueToken || !strings.HasPrefix(strings.TrimSpace(c.Token.Value), "%") {
					text.WriteString(lit.Val(c.Token, false))
				}
				c = c.NextSibling
			}
			for _, match := range sheetRef.FindAllStringSubmatch(text.String(), -1) {
				refs[match[1]] = true
			}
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
			return nil, err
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

		sf, err := dir.Open(path.Join(e.Name(), "sheet.lit"))
		if err != nil {
			return nil, err
		}
		s, err := ParseSheet(sf)
		if err != nil {
			return nil, err
		}
		if err := sf.Close(); err != nil {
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
