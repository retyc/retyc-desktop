//go:build darwin || linux

package handover

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const agentEnv = "RETYC_TEST_GATE_AGENT"

// TestMain plays the agent when TestGate starts this binary as another process.
func TestMain(m *testing.M) {
	// Never the bus of the real session: a gate takes a name there.
	_ = os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nowhere")
	lock := os.Getenv(agentEnv)
	if lock == "" {
		os.Exit(m.Run())
	}
	agent, err := NewGate(lock, "test", Launch{})
	if err != nil {
		os.Exit(1)
	}
	first := agent.Claim()
	fmt.Println(agent.Claim() && first) // claiming twice is harmless
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		switch in.Text() {
		case "listening":
			agent.SetListening()
		case "closing", "open":
			agent.SetClosing(in.Text() == "closing")
		case "failed":
			agent.SetFailed()
		}
		fmt.Println("done")
	}
}

// TestGate plays a second launch, while the agent is another process, here
// killed at the end.
func TestGate(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "data", "agent.lock")
	file := filepath.Join(t.TempDir(), "-é.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := NewGate(lock, "com.example.test", Launch{Paths: []string{file, "/nowhere/x", "-n"}})
	if err != nil {
		t.Fatal(err)
	}
	var opened []string
	second.open = recorder(&opened)
	agent := exec.CommandContext(t.Context(), os.Args[0]) //nolint:gosec // G204: this test binary
	agent.Env = append(os.Environ(), agentEnv+"="+lock)
	in, err := agent.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := agent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Process.Kill() })
	out := bufio.NewScanner(stdout)
	if !out.Scan() || out.Text() != "true" {
		t.Fatalf("the first launch is not the agent: %q", out.Text())
	}
	if second.Claim() || second.State() != Starting {
		t.Fatalf("second launch of an agent that starts: state %d", second.State())
	}
	for _, step := range []struct {
		order string
		want  State
	}{{"listening", Listening}, {"closing", Closing}, {"open", Listening}, {"failed", Failed}, {"closing", Closing}} {
		if _, err := fmt.Fprintln(in, step.order); err != nil || !out.Scan() {
			t.Fatalf("order %q: %v", step.order, err)
		}
		if got := second.State(); got != step.want {
			t.Errorf("state after %q = %d, want %d", step.order, got, step.want)
		}
	}
	second.SetFailed() // not its state to tell
	if got := second.State(); got != Closing {
		t.Errorf("state = %d, want Closing", got)
	}
	if !second.Deliver() || !slices.Equal(opened, recorded("com.example.test", second.launch, file)) {
		t.Errorf("open %q", opened)
	}
	if err := agent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = agent.Wait()
	if got := second.State(); got != Closing {
		t.Errorf("state without an agent = %d, want Closing", got)
	}
	if got := Enter(second, 5*time.Second, 10*time.Millisecond); got != Claimed || second.State() != Starting {
		t.Errorf("after the end of the agent: %d, state %d", got, second.State())
	}
	opened = nil
	second.Release()
	if !second.Claim() {
		t.Error("a released session cannot be claimed")
	}
	hidden, err := NewGate(lock, "com.example.test", Launch{Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	hidden.open = second.open
	if hidden.Claim() || !hidden.Deliver() || opened != nil {
		t.Error("the launch at session start gives something")
	}
}

// A launch that comes while another one claims the session never reads what the
// last agent left.
func TestGateStaleState(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "agent.lock")
	gate := func() *Gate {
		g, err := NewGate(lock, "test", Launch{})
		if err != nil {
			t.Fatal(err)
		}

		return g
	}
	last, next, other := gate(), gate(), gate()
	if !last.Claim() {
		t.Fatal("the session cannot be claimed")
	}
	last.SetFailed()
	if got := other.State(); got != Failed {
		t.Fatalf("state = %d, want Failed", got)
	}
	last.Release()
	if got := other.State(); got != Closing {
		t.Errorf("state left by the last agent = %d, want Closing", got)
	}
	// Claim, stopped between its two steps.
	if !flock(next.state, unix.LOCK_EX) || !flock(next.file, unix.LOCK_EX|unix.LOCK_NB) {
		t.Fatal("the session cannot be claimed again")
	}
	read := make(chan State, 1)
	go func() { read <- other.State() }()
	select {
	case got := <-read:
		t.Fatalf("state %d read during a claim", got)
	case <-time.After(50 * time.Millisecond):
	}
	next.owned = true
	next.tell(Starting)
	flock(next.state, unix.LOCK_UN)
	if got := <-read; got != Starting {
		t.Errorf("state = %d, want Starting", got)
	}
}
