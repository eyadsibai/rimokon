package ci

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// What goes wrong is said in one form (#651): "rimokon: [device: ][part: ]reason". naming.Front writes how it begins, and
// cli's say, die and usage go through it. So all that the program writes to the standard error begins like that, but for
// what these functions write, each with its reason. Another function that writes otherwise fails the test, and so does a
// name here that nothing needs any more.
var otherwiseBegun = []struct {
	why string
	in  []string
}{
	{"it talks with the person, as setup and pairing do: a question, what to do at the TV, what was done with the answer", []string{
		"internal/caster/speakers_command.go command.asks",
		"internal/cli/ask.go beam.ask",
		"internal/cli/library.go beam.libraryAdd",
		"internal/cli/media.go command.somebodyThere",
		"internal/cli/remote.go beam.remoteSetup",
		"internal/cli/setup.go beam.cantSave",
		"internal/cli/setup_names.go beam.askName",
		"internal/cli/setup_pair.go beam.pairAt",
		"internal/cli/setup_pair.go beam.pairNew",
		"internal/cli/setup_tvs.go beam.makeCurrent",
		"internal/cli/setup_tvs.go beam.offerADB",
		"internal/cli/setup_tvs.go beam.setUpTV",
		"internal/cli/setup_tvs.go beam.setUpTVs",
		"internal/cli/setup_tvs.go beam.withoutShut",
		"internal/cli/setup_undo.go beam.announceSetupRollback",
		"internal/cli/setup_undo.go beam.putBack",
		"internal/drivers/lg/tv.go TV.awaitRegistration",
	}},
	{"what it does now, as that takes a while or asks for a password", []string{
		"internal/cli/discover.go beam.discoverUntil",
		"internal/cli/firewall.go beam.sudo",
	}},
	{"whole lines, which begin with the program's name already", []string{
		"internal/cli/discover.go search",
		"internal/cli/move_app.go movePair.passOnWarnings",
	}},
	{"a name that isn't the program's, which it was run by", []string{
		"cmd/rimokon/main.go run",
		"internal/qthost/qthost.go Main",
		"internal/qthost/qthost.go ask",
	}},
	{"the reason alone, for the command that started it: that one says it", []string{
		"internal/qthost/qthost.go daemonize",
	}},
}

// notTheProgram are the packages that the test doesn't read: the tests and their simulators, and the tools for developers.
var notTheProgram = []string{"internal/ci", "internal/contract", "internal/e2e", "internal/sim", "internal/testguard",
	"internal/installer", "internal/atvemulatorhelper", "internal/drivers/speaker/speakertest", "internal/shared/apps/generate.go"}

// isStderr is whether w is the standard error, by the names it has in the program.
func isStderr(w ast.Expr) bool {
	switch w := w.(type) {
	case *ast.Ident:
		return slices.Contains([]string{"stderr", "errs", "notice"}, w.Name)
	case *ast.SelectorExpr:
		return slices.Contains([]string{"stderr", "Stderr", "Err", "err", "notice"}, w.Sel.Name)
	case *ast.CallExpr:
		return isStderr(w.Fun)
	}
	return false
}

// addedUp are the texts that an expression adds up, in order.
func addedUp(e ast.Expr) []ast.Expr {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.ADD {
		return append(addedUp(b.X), addedUp(b.Y)...)
	}
	return []ast.Expr{e}
}

// ofNaming is whether e is naming.<name>, called or not.
func ofNaming(e ast.Expr, name string) bool {
	if c, ok := e.(*ast.CallExpr); ok {
		e = c.Fun
	}
	s, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	of, ok := s.X.(*ast.Ident)
	return ok && of.Name == "naming" && s.Sel.Name == name
}

func literal(e ast.Expr) string {
	if l, ok := e.(*ast.BasicLit); ok && l.Kind == token.STRING {
		s, _ := strconv.Unquote(l.Value)
		return s
	}
	return ""
}

// wellBegun is whether a function of fmt or io writes these as a message: the program's name, a colon, and by naming.Front alone
// what it's about.
func wellBegun(function string, written []ast.Expr) bool {
	if len(written) == 0 {
		return true // an empty line
	}
	first := addedUp(written[0])
	if format := literal(first[0]); function == "Fprintf" && len(written) > 1 && strings.HasPrefix(format, "%s") {
		return ofNaming(written[1], "Front") || ofNaming(written[1], "Command") && strings.HasPrefix(format, "%s: ")
	}
	return ofNaming(first[0], "Front") || ofNaming(first[0], "Command") && len(first) > 1 && strings.HasPrefix(literal(first[1]), ":")
}

// partFirst is a part's name before the colon that belongs after the program's name: "rimokon web: ...".
var partFirst = regexp.MustCompile(`^ [a-z-]+: `)

// place is a line that writes to the standard error, and the function it's in.
type place struct {
	line int
	in   string
}

// messagesOf are the places in a file that write to the standard error otherwise than wellBegun, and the lines where a part's
// name comes before the colon.
func messagesOf(path string, src any) (otherwise []place, parts []int, err error) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil, err
	}
	lineOf := func(n ast.Node) int { return set.Position(n.Pos()).Line }
	for _, d := range file.Decls {
		name := ""
		if f, ok := d.(*ast.FuncDecl); ok {
			name = f.Name.Name
			if f.Recv != nil {
				name = strings.TrimPrefix(types.ExprString(f.Recv.List[0].Type), "*") + "." + name
			}
		}
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				s, ok := n.Fun.(*ast.SelectorExpr)
				if !ok {
					break
				}
				of, _ := s.X.(*ast.Ident)
				does := s.Sel.Name
				if of != nil && (of.Name == "fmt" && strings.HasPrefix(does, "Fprint") || of.Name == "io" && does == "WriteString") {
					if len(n.Args) > 0 && isStderr(n.Args[0]) && !wellBegun(does, n.Args[1:]) {
						otherwise = append(otherwise, place{lineOf(n), name})
					}
				} else if (does == "Write" || does == "WriteString") && isStderr(s.X) {
					otherwise = append(otherwise, place{lineOf(n), name})
				}
			case *ast.BinaryExpr:
				all := addedUp(n)
				for i, e := range all[1:] {
					if (ofNaming(all[i], "Command") || ofNaming(all[i], "New")) && partFirst.MatchString(literal(e)) {
						parts = append(parts, lineOf(e))
					}
				}
			case *ast.BasicLit:
				if after, ok := strings.CutPrefix(literal(n), "rimokon"); ok && partFirst.MatchString(after) {
					parts = append(parts, lineOf(n))
				}
			}
			return true
		})
	}
	return otherwise, slices.Compact(parts), nil
}

func TestMessagesOf(t *testing.T) {
	otherwise, parts, err := messagesOf("a.go", `package a
func (b *beam) well(err error) {
	say(b.stderr, err)
	fmt.Fprintln(b.stderr, naming.Front("living", "pipe")+err.Error())
	fmt.Fprintf(os.Stderr, "%serror: %v\n", naming.Front("web"), err)
	fmt.Fprintf(b.stderr, "%s: %v\n", naming.Command(), err)
	fmt.Fprintln(b.stderr, naming.Command()+": see "+naming.Command()+" help")
	fmt.Fprintln(b.stderr)
	fmt.Fprintln(b.stdout, "12")
}
func (b *beam) otherwise(err error) {
	fmt.Fprintln(b.stderr, err)
	fmt.Fprintf(b.stderr, "%v: %v\n", "web", err)
	fmt.Fprintf(tv.stderr(), "%s %v\n", naming.Command(), err)
	io.WriteString(os.Stderr, "warning: late\n")
	c.stderr.Write([]byte("late\n"))
}
func parts() {
	fmt.Fprintln(b.stderr, naming.Command()+" web: late")
	s.WarnOnInvalidConfig(w, naming.Command()+" pipe: ")
	say(w, "rimokon mcp: late")
}`)
	wantOtherwise := []place{{12, "beam.otherwise"}, {13, "beam.otherwise"}, {14, "beam.otherwise"}, {15, "beam.otherwise"}, {16, "beam.otherwise"}, {19, "parts"}}
	wantParts := []int{19, 20, 21}
	if err != nil || !slices.Equal(otherwise, wantOtherwise) || !slices.Equal(parts, wantParts) {
		t.Errorf("%v and %v, %v, want %v and %v", otherwise, parts, err, wantOtherwise, wantParts)
	}
}

func TestMessagesBeginInOneForm(t *testing.T) {
	needed := map[string]bool{} // each of otherwiseBegun, and whether it writes otherwise
	for _, e := range otherwiseBegun {
		for _, in := range e.in {
			if _, twice := needed[in]; twice || e.why == "" {
				t.Errorf("listed twice, or without a reason: %s", in)
			}
			needed[in] = false
		}
	}
	files := 0
	read := func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("../..", path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if slices.Contains(notTheProgram, rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || slices.Contains(notTheProgram, rel) {
			return nil
		}
		files++
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		otherwise, parts, err := messagesOf(rel, src)
		for _, p := range otherwise {
			in := rel + " " + p.in
			if _, listed := needed[in]; !listed {
				t.Errorf("%s:%d writes to the standard error without the program's name first: use say, die, usage or naming.Front; "+
					"or list %q here with its reason", rel, p.line, in)
			} else {
				needed[in] = true
			}
		}
		for _, line := range parts {
			t.Errorf(`%s:%d: a part's name comes after the program's name and its colon ("rimokon: web: ..."): use naming.Front`, rel, line)
		}
		return err
	}
	for _, dir := range []string{"../../cmd/rimokon", "../../internal"} {
		if err := filepath.WalkDir(dir, read); err != nil {
			t.Fatal(err)
		}
	}
	if files < 300 {
		t.Errorf("read %d files only", files)
	}
	for in, needs := range needed {
		if !needs {
			t.Errorf("nothing needs this any more, or its name changed: %s", in)
		}
	}
}
