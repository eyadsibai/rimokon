package config

import (
	"slices"
	"strings"
	"testing"
)

// AddressVariables names each variable once, in an order that stays, and casting's with them.
func TestAddressVariables(t *testing.T) {
	want := []string{"RIMOKON_ANDROIDTV_HOST", "RIMOKON_CAST_HOST", "RIMOKON_CEC_ADAPTER", "RIMOKON_FIRETV_HOST", "RIMOKON_LG_HOST", "RIMOKON_ROKU_HOST", "RIMOKON_SAMSUNG_HOST"}
	if got := AddressVariables(); !slices.Equal(got, want) {
		t.Errorf("AddressVariables() = %q, want %q", got, want)
	}
}

// People set RIMOKON_X. A kind that reads another name is never told of it, and nothing says so.
func TestEachAddressVariableHasANameForPeople(t *testing.T) {
	for _, name := range AddressVariables() {
		if !strings.HasPrefix(name, "RIMOKON_") {
			t.Errorf("%s isn't a name that people set", name)
		}
	}
}
