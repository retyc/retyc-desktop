//go:build windows

package handover

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

const agentEnv = "RETYC_TEST_GATE_AGENT"

// TestMain plays the agent when TestGate starts this binary as another process.
func TestMain(m *testing.M) {
	id := os.Getenv(agentEnv)
	if id == "" {
		os.Exit(m.Run())
	}
	agent, err := NewGate(id, nil, "")
	if err != nil {
		os.Exit(1)
	}
	first := agent.Claim()
	fmt.Println(agent.Claim() && first) // claiming twice is harmless
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		agent.SetClosing(in.Text() == "closing")
		fmt.Println("done")
	}
}

// TestGate plays a second launch, while the agent is another process: Windows
// gives the mutex back when that one ends, here killed.
func TestGate(t *testing.T) {
	id := fmt.Sprintf("com.retyc.desktop.test.%d.%d", os.Getpid(), time.Now().UnixNano())
	second, err := NewGate(id, []string{"retyc", "--send", `C:\é`}, `C:\`)
	if err != nil {
		t.Fatal(err)
	}
	agent := exec.CommandContext(t.Context(), os.Args[0]) //nolint:gosec // G204: this test binary
	agent.Env = append(os.Environ(), agentEnv+"="+id)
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
	if second.Claim() || second.State() != Starting || second.Deliver() {
		t.Fatalf("second launch of an agent without a window: state %d", second.State())
	}
	for _, step := range []struct {
		order string
		want  State
	}{{"closing", Closing}, {"open", Starting}, {"closing", Closing}} {
		if _, err := fmt.Fprintln(in, step.order); err != nil || !out.Scan() {
			t.Fatalf("order %q: %v", step.order, err)
		}
		if got := second.State(); got != step.want {
			t.Errorf("state after %q = %d, want %d", step.order, got, step.want)
		}
	}
	if err := agent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if got := Enter(second, 5*time.Second, 10*time.Millisecond); got != Claimed {
		t.Errorf("after the end of the agent: %d, want Claimed", got)
	}
	// Windows gives the mutex back a moment before it closes the events.
	for end := time.Now().Add(5 * time.Second); second.State() == Closing && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if got := second.State(); got != Starting {
		t.Errorf("state = %d, want Starting: the killed agent was quitting", got)
	}
	second.SetFailed()
	if got := second.State(); got != Failed {
		t.Errorf("state = %d, want Failed", got)
	}
	if !second.FirstToTell() || second.FirstToTell() {
		t.Error("the time-out is not told once")
	}
}
