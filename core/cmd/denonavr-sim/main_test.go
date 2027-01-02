//go:build linux || darwin

package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// The test binary runs main itself when asked to: denonavr-sim as a test can start it.
func TestMain(m *testing.M) {
	if os.Getenv("DENONAVR_SIM_RUN_MAIN") == "1" {
		main()
		return
	}
	os.Setenv("RIMOKON_NO_DISCOVERY", "1")
	os.Exit(m.Run())
}

func command(args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "DENONAVR_SIM_RUN_MAIN=1")
	return cmd
}

// Its first line says the port, where a receiver tells its volume: -34.5 dB, 45.5 on its own scale.
func TestSaysWhereItListens(t *testing.T) {
	cmd := command()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(simtest.StopIfRunning(cmd))
	line, _ := bufio.NewReader(out).ReadString('\n')
	m := regexp.MustCompile(`^Denon receiver simulator on (127\.0\.0\.1:\d+)\n$`).FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("first line %q", line)
	}
	conn, err := net.Dial("tcp", m[1])
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprint(conn, "MV?\r")
	said, want := "", "Z2OFF\rMVMAX 98\rMV455\r"
	for r := bufio.NewReader(conn); len(said) < len(want); {
		event, err := r.ReadString('\r')
		if err != nil {
			t.Fatalf("after %q: %v", said, err)
		}
		said += event
	}
	if said != want {
		t.Errorf("its volume: %q, want %q", said, want)
	}
	cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err != nil {
		t.Errorf("after SIGTERM: %v", err)
	}
}

func TestRefuses(t *testing.T) {
	for _, args := range [][]string{{"--host", "192.0.2.40"}, {"--host", "localhost"}, {"--port", "-1"}, {"--port", "70000"}, {"--port", "x"}, {"--no-such"}} {
		if out, err := command(args...).CombinedOutput(); err == nil || len(out) == 0 {
			t.Errorf("%v: %v %s", args, err, out)
		}
	}
}
