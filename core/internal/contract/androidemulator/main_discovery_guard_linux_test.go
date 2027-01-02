package androidemulator

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/recorder"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

func TestMain(m *testing.M) {
	recorder.Main() // this binary is arecord too (emulator.records)
	testguard.Main(m)
}
