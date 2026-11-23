package autostart

import "testing"

func TestCommand(t *testing.T) {
	got := Command(`C:\Program Files\Retyc\retyc-desktop.exe`)
	if want := `"C:\Program Files\Retyc\retyc-desktop.exe" --autostart`; got != want {
		t.Fatalf("Command = %q, want %q", got, want)
	}
}

func TestRequested(t *testing.T) {
	if !Requested([]string{"--autostart"}) || !Requested([]string{"-Embedding", "--autostart"}) {
		t.Fatal("the flag is not seen")
	}
	if Requested(nil) || Requested([]string{"-Embedding"}) || Requested([]string{"--autostart=1"}) {
		t.Fatal("a launch without the flag is taken for the one at session start")
	}
}
