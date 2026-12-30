// Package handover makes one agent of the launches of a user session. The
// first launch claims the session and starts; the others give it their
// arguments and exit, before any work of the start-up: Windows Explorer starts
// one process per item selected, up to 100 at once.
//
// Wails has a single instance of its own, but its second instance exits at
// once, and what it was given is lost, when the first has not created its
// window yet. Here a launch waits, within a bound, for the agent to listen.
package handover

import "time"

// State is where the agent of the session stands, seen from another launch.
type State int

// The states of the agent.
const (
	// Starting: it does not listen yet, or nothing tells of it.
	Starting State = iota
	// Listening: it takes the arguments of other launches.
	Listening
	// Closing: it is quitting, what it is given would be lost.
	Closing
	// Failed: it cannot start, and tells the user why.
	Failed
)

// Peer is what a launch sees of the others.
type Peer interface {
	// Claim makes this launch the agent of the session; false while another
	// one is.
	Claim() bool
	// State returns the state of the agent.
	State() State
	// Deliver gives the arguments of this launch to the agent, and reports
	// whether it took them. They may be given twice: the agent ignores a path
	// it has already.
	Deliver() bool
}

// Outcome is how a launch entered the session.
type Outcome int

// The outcomes of Enter.
const (
	// Claimed: this launch is the agent, and goes on starting.
	Claimed Outcome = iota
	// Delivered: the agent took the arguments.
	Delivered
	// Refused: the agent failed to start, and told the user.
	Refused
	// TimedOut: the arguments could not be given.
	TimedOut
)

// Enter claims the session or gives the arguments to its agent, trying again
// every period until limit. A launch that waits takes over an agent that ends.
func Enter(p Peer, limit, period time.Duration) Outcome {
	for deadline := time.Now().Add(limit); ; time.Sleep(period) {
		if p.Claim() {
			return Claimed
		}
		switch p.State() {
		case Failed:
			return Refused
		case Listening:
			// An agent that began to quit meanwhile may have dropped them.
			if p.Deliver() && p.State() != Closing {
				return Delivered
			}
		case Starting, Closing:
		}
		if !time.Now().Before(deadline) {
			return TimedOut
		}
	}
}
