package ui

import "testing"

func TestIconEntryMatches(t *testing.T) {
	const exe = `C:\Program Files\Retyc\retyc-desktop.exe`
	folders := map[string]string{
		"{6D809377-6AF0-444B-8957-A3773F02200E}": `C:\Program Files`,
		"{7C5A40EF-A0FB-4BFC-874A-C0F2E0B9FA8E}": `C:\Program Files (x86)`,
	}
	cases := []struct {
		value string
		want  bool
	}{
		{`C:\Program Files\Retyc\retyc-desktop.exe`, true},
		{`c:\program files\retyc\RETYC-DESKTOP.EXE`, true},
		{`{6D809377-6AF0-444B-8957-A3773F02200E}\Retyc\retyc-desktop.exe`, true},
		{`{6d809377-6af0-444b-8957-a3773f02200e}\retyc\Retyc-Desktop.exe`, true},
		// Same name under another known folder.
		{`{7C5A40EF-A0FB-4BFC-874A-C0F2E0B9FA8E}\Retyc\retyc-desktop.exe`, false},
		// An unknown folder: the rest of the path decides.
		{`{F1B32785-6FBA-4FCF-9D55-7B8E7F157091}\Retyc\retyc-desktop.exe`, true},
		{`{F1B32785-6FBA-4FCF-9D55-7B8E7F157091}\Other\retyc-desktop.exe`, false},
		{`{F1B32785-6FBA-4FCF-9D55-7B8E7F157091}\esktop.exe`, false},
		{`C:\Program Files\Other\retyc-desktop.exe`, false},
		{`C:\Program Files\Retyc\retyc-desktop.exe.bak`, false},
		{`{6D809377-6AF0-444B-8957-A3773F02200E}`, false},
		{`{broken\Retyc\retyc-desktop.exe`, false},
		{``, false},
	}
	for _, tc := range cases {
		if got := iconEntryMatches(tc.value, exe, folders); got != tc.want {
			t.Errorf("iconEntryMatches(%q) = %t, want %t", tc.value, got, tc.want)
		}
	}
	if iconEntryMatches(`C:\x.exe`, "", folders) {
		t.Error("an unknown executable matched")
	}
}
