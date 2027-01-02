//go:build linux || darwin

package firetv

import "testing"

// Where several TVs are set up, what the pipe refuses begins with its TV's name. It goes on with the next line (#651).
func TestPipeARefusalSaysWhichTV(t *testing.T) {
	h := newTV(t, nil)
	h.settings("[tv.other]\nkind = 'roku'\nhost = '127.0.0.60'\n")
	p := h.pipe()
	p.Write("key NOTHING\nkey UP\n")
	h.pressed(1)
	p.ends("rimokon: den: pipe: key: unknown key 'NOTHING'\n")
	h.keys(19)
}
