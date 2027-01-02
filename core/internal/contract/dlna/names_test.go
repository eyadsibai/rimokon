//go:build linux || darwin

package dlna

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func TestNames_ANumber(t *testing.T)    { names(t, false) }
func TestNames_ALocalName(t *testing.T) { names(t, true) }

func names(t *testing.T, local bool) {
	r := newRenderer(t)
	h, alternate := contract.New(t).AlternateAddress(r.host, local)
	contract.SameAddress(t, r.host, alternate, func(host string) ([]contract.CommandWords, struct{}) {
		r.set("STOPPED", "21")
		h.ConfigTOML("default = 'box'\n[tv.box]\nkind = 'dlna'\nhost = '" + host + "'\n")
		return []contract.CommandWords{
			contract.Words(h.Rimokon("vol", "7")),
			contract.Words(h.Rimokon("vol")),
			contract.Words(h.Rimokon("tv", "status")),
		}, struct{}{}
	})
}
