package ci

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// Drivers get the address for one command from config.OtherAddress (#613).
func TestDriversUseTheAddressTable(t *testing.T) {
	names := config.AddressVariables()
	files := token.NewFileSet()
	filesToCheck, err := filepath.Glob("../drivers/*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range filesToCheck {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(files, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				name, _ := strconv.Unquote(lit.Value)
				if slices.Contains(names, name) {
					t.Errorf("%s names %s directly", files.Position(lit.Pos()), name)
				}
			}
			return true
		})
	}
}
