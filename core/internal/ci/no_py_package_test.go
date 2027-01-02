package ci

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// pyPackage is an import path of a package called py, whose names said where a rule came from and
// not what it does (#613). textfmt, jsonv and weburl have the rules.
func pyPackage(path string) bool {
	return strings.HasPrefix(path, "github.com/eyadsibai/rimokon/core/") && strings.HasSuffix(path, "/py")
}

// A branch from before internal/py was deleted could bring it back with its merge.
func TestNoPackageIsCalledPy(t *testing.T) {
	core, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	err = filepath.WalkDir(core, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		read++
		rel, _ := filepath.Rel(core, path)
		if filepath.Base(filepath.Dir(path)) == "py" || file.Name.Name == "py" {
			t.Errorf("%s is in a package called py: put it in shared/textfmt, jsonv or weburl, by what it does", rel)
		}
		for _, i := range file.Imports {
			if name, err := strconv.Unquote(i.Path.Value); err == nil && pyPackage(name) {
				t.Errorf("%s imports %s: call shared/textfmt, jsonv or weburl", rel, name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read < 500 {
		t.Errorf("read %d Go files: this test looks in the wrong place", read)
	}
}
