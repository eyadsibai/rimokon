package denonavr

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	os.Setenv("RIMOKON_NO_DISCOVERY", "1")
	os.Exit(m.Run())
}
