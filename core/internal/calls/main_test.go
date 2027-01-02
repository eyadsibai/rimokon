package calls

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/pactl"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == Tool {
		os.Exit(pactl.Main(os.Args[1:]))
	}
	testguard.Main(m)
}
