package config

import (
	"slices"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// AddressVariables names each variable once, in an order that stays, and casting's with them.
func TestAddressVariables(t *testing.T) {
	want := []string{"ANDROIDTV_HOST", "BEAM_FIRETV_HOST", "CAST_HOST", "CECTV_ADAPTER", "LGTV_HOST", "ROKUTV_HOST", "SAMSUNGTV_HOST"}
	if got := AddressVariables(); !slices.Equal(got, want) {
		t.Errorf("AddressVariables() = %q, want %q", got, want)
	}
}

// People set RIMOKON_X. Without a line in naming's table, one is read by no driver, and nothing says so.
func TestEachAddressVariableHasANameForPeople(t *testing.T) {
	for _, name := range AddressVariables() {
		if now := naming.NewVariable(name); now == "" || naming.Variable(now) != name {
			t.Errorf("%s has the name %q for people, which is read as %s", name, now, naming.Variable(now))
		}
	}
}
