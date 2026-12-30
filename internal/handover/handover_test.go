package handover

import (
	"testing"
	"time"
)

// step is what the peer answers at one attempt.
type step struct {
	claim   bool
	state   State
	refuses bool // Deliver fails
	quits   bool // the agent begins to quit as it is given the arguments
}

// fakePeer plays its steps, then repeats the last one.
type fakePeer struct {
	steps     []step
	at        int
	delivered int
}

func (p *fakePeer) current() step { return p.steps[min(p.at, len(p.steps))-1] }

func (p *fakePeer) Claim() bool {
	p.at++

	return p.current().claim
}

func (p *fakePeer) State() State { return p.current().state }

func (p *fakePeer) Deliver() bool {
	if p.current().refuses {
		return false
	}
	p.delivered++
	if p.current().quits {
		p.at++
	}

	return true
}

func TestEnter(t *testing.T) {
	for _, tt := range []struct {
		name      string
		steps     []step
		want      Outcome
		delivered int
	}{
		{"first launch", []step{{claim: true}}, Claimed, 0},
		{"agent running", []step{{state: Listening}}, Delivered, 1},
		{"cold start: the agent has no window yet", []step{{}, {}, {}, {state: Listening}}, Delivered, 1},
		{"agent slow to answer", []step{{state: Listening, refuses: true}, {state: Listening}}, Delivered, 1},
		{"agent quitting: never given to it", []step{{state: Closing}, {state: Closing}, {claim: true}}, Claimed, 0},
		{
			"agent that quits as it is told",
			[]step{{state: Listening, quits: true}, {state: Closing}, {claim: true}},
			Claimed, 1,
		},
		{"agent that dies while starting", []step{{}, {claim: true}}, Claimed, 0},
		{"agent that cannot start", []step{{}, {state: Failed}}, Refused, 0},
		{"agent that never listens", []step{{}}, TimedOut, 0},
		{"agent that never answers", []step{{state: Listening, refuses: true}}, TimedOut, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := &fakePeer{steps: tt.steps}
			if got := Enter(p, 20*time.Millisecond, time.Millisecond); got != tt.want || p.delivered != tt.delivered {
				t.Fatalf("Enter = %d with %d deliveries, want %d with %d", got, p.delivered, tt.want, tt.delivered)
			}
		})
	}
}
