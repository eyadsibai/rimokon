package microphone

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/recorder"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

func TestMain(m *testing.M) {
	recorder.Main() // the recorders are this binary again, under their names
	testguard.Main(m)
}
