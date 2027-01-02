package config

import (
	"slices"
	"testing"
)

// AddressVariables names each variable once, in an order that stays, and casting's with them.
func TestAddressVariables(t *testing.T) {
	want := []string{"ANDROIDTV_HOST", "CAST_HOST", "CECTV_ADAPTER", "FIRETV_HOST", "LGTV_HOST", "ROKUTV_HOST", "SAMSUNGTV_HOST"}
	if got := AddressVariables(); !slices.Equal(got, want) {
		t.Errorf("AddressVariables() = %q, want %q", got, want)
	}
}
