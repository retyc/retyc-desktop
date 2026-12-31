package handover

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/retyc/retyc-desktop/internal/xdg/bustest"
)

// recorder returns an opener that keeps what the system is asked in opened.
func recorder(opened *[]string) opener {
	return func(id string, l Launch) error {
		*opened = append([]string{id}, l.Paths...)

		return nil
	}
}

// recorded is what recorder keeps of a launch: the agent looks at the paths
// itself.
func recorded(id string, l Launch, _ string) []string { return append([]string{id}, l.Paths...) }

func TestBus(t *testing.T) {
	bustest.Start(t)
	const id = "com.example.test"
	if err := openAgent(id, Launch{}); err == nil {
		t.Error("a launch is delivered without an agent")
	}
	got := make(chan []string, 4) // no lock: one message at a time
	err := Serve(id, Receiver{
		Show:    func(token string) { got <- []string{"show", token} },
		Send:    func(paths []string, token string) { got <- append([]string{"send", token}, paths...) },
		Refused: func() { got <- []string{"refused"} },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		l    Launch
		want []string
		fail bool
	}{
		{l: Launch{Token: "gnome/x_TIME42"}, want: []string{"show", "gnome/x_TIME42"}}, //nolint:gosec // G101: no secret
		{l: Launch{Token: "a b"}, want: []string{"show", ""}},
		{l: Launch{Send: true}, want: []string{"send", ""}},
		{
			l:    Launch{Send: true, Token: "t", Paths: []string{"/a b/é\n", "/x\xff", "/a/../-n"}},
			want: []string{"send", "t", "/a b/é\n", "/x\xff", "/-n"},
		},
		{l: Launch{Send: true, Paths: []string{"/a", "b"}}, want: []string{"refused"}, fail: true},
	} {
		if err := openAgent(id, c.l); (err != nil) != c.fail {
			t.Errorf("%q: %v", c.want, err)
		}
		if m := <-got; !slices.Equal(m, c.want) {
			t.Errorf("got %q, want %q", m, c.want)
		}
	}
	if err := Serve(id, Receiver{}); err == nil {
		t.Error("two agents listen")
	}
}

func TestAcceptedPaths(t *testing.T) {
	long := []byte("/" + strings.Repeat("a", maxPath-1))
	for name, c := range map[string]struct {
		raw [][]byte
		ok  bool
	}{
		"none":      {nil, true},
		"longest":   {[][]byte{long}, true},
		"too long":  {[][]byte{append(slices.Clone(long), 'a')}, false},
		"empty":     {[][]byte{{}}, false},
		"relative":  {[][]byte{[]byte("a")}, false},
		"zero":      {[][]byte{[]byte("/a\x00b")}, false},
		"too many":  {make([][]byte, maxPaths+1), false},
		"too heavy": {slices.Repeat([][]byte{long}, maxBytes/maxPath+1), false},
	} {
		if _, ok := acceptedPaths(c.raw); ok != c.ok {
			t.Errorf("%s: accepted = %t", name, ok)
		}
	}
	if got := cleanToken(strings.Repeat("a", maxToken+1)); got != "" {
		t.Error("a token too long is kept")
	}
}

// otherLock returns a gate whose lock is its own, as a launch that sees another
// runtime directory has.
func otherLock(t *testing.T, l Launch) *Gate {
	t.Helper()
	g, err := NewGate(filepath.Join(t.TempDir(), "lock"), "com.example.test", l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		g.Release()
		held.Store(nil)
	})

	return g
}

// The name on the bus makes one agent of launches that do not share a lock.
func TestGateOtherLock(t *testing.T) {
	bustest.Start(t)
	agent := otherLock(t, Launch{})
	second := otherLock(t, Launch{Send: true, Paths: []string{"/a"}})
	if Running(agent.id) || second.State() != Closing || !agent.Claim() {
		t.Fatal("the first launch is not the agent")
	}
	if !Running(agent.id) || second.Claim() || second.State() != Starting || second.Deliver() {
		t.Error("a second launch of an agent that starts is not told to wait")
	}
	var sent atomic.Int32
	if err := Serve(agent.id, Receiver{Send: func([]string, string) { sent.Add(1) }}); err != nil {
		t.Fatal(err)
	}
	if got := Enter(second, 300*time.Millisecond, 10*time.Millisecond); got != TimedOut || sent.Load() != 0 {
		t.Errorf("before the agent listens: %d, %d messages", got, sent.Load())
	}
	agent.SetListening()
	if got := Enter(second, 5*time.Second, 10*time.Millisecond); got != Delivered || sent.Load() != 1 {
		t.Errorf("once the agent listens: %d, %d messages", got, sent.Load())
	}
	agent.SetFailed()
	if got := Enter(second, 5*time.Second, 10*time.Millisecond); got != Refused {
		t.Errorf("after a failure: %d", got)
	}
	// It quits: the launch waits for its end, and takes over.
	agent.SetClosing(true)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		time.Sleep(200 * time.Millisecond)
		agent.Release()
	}()
	if got := Enter(second, 5*time.Second, 10*time.Millisecond); got != Claimed || sent.Load() != 1 {
		t.Errorf("after the end of the agent: %d, %d messages", got, sent.Load())
	}
	<-ended
}

func TestGateSimultaneous(t *testing.T) {
	bustest.Start(t)
	gates := make([]*Gate, 20)
	for i := range gates {
		gates[i] = otherLock(t, Launch{})
	}
	var claimed atomic.Int32
	var all sync.WaitGroup
	for _, g := range gates {
		all.Go(func() {
			if g.Claim() {
				claimed.Add(1)
			}
		})
	}
	all.Wait()
	if n := claimed.Load(); n != 1 {
		t.Errorf("%d agents", n)
	}
}

// Without a session bus, the lock alone decides.
func TestGateWithoutABus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nowhere")
	g := otherLock(t, Launch{})
	if Running(g.id) || g.State() != Closing || !g.Claim() || g.State() != Starting {
		t.Error("the session cannot be claimed")
	}
}
