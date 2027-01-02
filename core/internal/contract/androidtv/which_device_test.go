//go:build linux || darwin

package androidtv

import "testing"

// Where several TVs are set up, what the pipe refuses begins with its TV's name. It goes on with the next line (#651).
func TestPipe_ARefusalSaysWhichTV(t *testing.T) {
	h := newTV(t)
	h.ConfigTOML("default = 'living'\n" + h.table("living", line{}) + "[tv.other]\nkind = 'roku'\nhost = '127.0.0.60'\n")
	p := h.started()
	p.send("key nonsense", "key DOWN")
	h.Until("the key after the refusal", func() bool { return len(h.state().Keys) > 0 })
	if got, want := p.finish(), "rimokon: living: pipe: key: unknown key 'nonsense'\n"; got != want {
		t.Errorf("stderr %q, want %q", got, want)
	}
	h.wantKeys("DPAD_DOWN")
}

// So does what the TV itself refuses.
func TestTheTVsOwnRefusalSaysWhichTV(t *testing.T) {
	h := newTV(t)
	h.ConfigTOML("default = 'living'\n" + h.table("living", line{}) + "[tv.other]\nkind = 'roku'\nhost = '127.0.0.60'\n")
	h.sim.Set(to{"refuse_keys": true})
	h.Rimokon("key", "up").Want(0, "", "rimokon: living: the TV reported an error (it refused remote_key_inject)\n")
}
