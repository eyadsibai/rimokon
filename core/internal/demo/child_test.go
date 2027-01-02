//go:build linux || darwin

package demo

import (
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
)

const childTestRun = "-test.run=^TestDemoChildHelper$"

// asChild skips t, unless these tests were started again with run, as the demo's child. The demo gives that its whole
// environment, and the child checks it to the letter. So what testguard has added goes again.
func asChild(t *testing.T, run string) {
	t.Helper()
	if !slices.Contains(os.Args, run) {
		t.Skip("it's for the demo's child")
	}
	os.Unsetenv("DBUS_SYSTEM_BUS_ADDRESS")
}

func TestDemoChildHelper(t *testing.T) {
	asChild(t, childTestRun)
	child, err := acceptChild(os.NewFile(3, "demo-control"))
	if err != nil {
		t.Fatal(err)
	}
	defer child.Close()
	if demomode.Active() == nil {
		t.Fatal("child started without policy")
	}
	if !demomode.Active().AllowsTCP(demomode.Active().Endpoints().LGTLS.String()) {
		t.Fatal("owned endpoint refused")
	}
	if os.Getenv("RIMOKON_NO_DISCOVERY") != "1" {
		t.Fatal("child can discover")
	}
	<-child.Context().Done()
}

func TestChildHandshakeAndParentLifetime(t *testing.T) {
	s, err := Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	link, fd, err := s.childLink()
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	cmd := exec.CommandContext(t.Context(), os.Args[0], childTestRun)
	cmd.Env = s.profile.environment(os.Environ())
	cmd.ExtraFiles = []*os.File{fd}
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		fd.Close()
		t.Fatal(err)
	}
	fd.Close()
	t.Cleanup(func() { cmd.Process.Kill() })
	if err := link.handshake(); err != nil {
		t.Fatal(err)
	}
	if err := link.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("child did not end normally when parent left: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("child outlived the session control channel")
	}
}

func TestChildRejectsAmbientProfileBeforeActivation(t *testing.T) {
	s, err := Start(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	link, fd, err := s.childLink()
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	cmd := exec.CommandContext(t.Context(), os.Args[0], childTestRun)
	cmd.Env = append(s.profile.environment(os.Environ()), "HOME="+t.TempDir(), "RIMOKON_LG_HOST=192.0.2.1")
	cmd.ExtraFiles = []*os.File{fd}
	var output strings.Builder
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		fd.Close()
		t.Fatal(err)
	}
	fd.Close()
	if err := link.handshake(); err == nil {
		t.Error("child authenticated an ambient profile")
	}
	if err := cmd.Wait(); err == nil || !strings.Contains(output.String(), "demo child environment") {
		t.Fatalf("wrong child refusal: %v %s", err, output.String())
	}
}
