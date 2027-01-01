package ui

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/transfer"
	"github.com/retyc/retyc-desktop/internal/unsent"
)

// TestMain runs the tests in French: the ones about English say so.
func TestMain(m *testing.M) {
	lang.Set(lang.French)
	os.Exit(m.Run())
}

// inEnglish selects English for the test, which must not be parallel.
func inEnglish(t *testing.T) {
	t.Helper()
	lang.Set(lang.English)
	t.Cleanup(func() { lang.Set(lang.French) })
}

func TestEnglishFormats(t *testing.T) {
	inEnglish(t)
	for size, want := range map[int64]string{
		0: "0 bytes", 1: "1 byte", 512: "512 bytes", 1024: "1 KB", 1536: "1.5 KB", 5 << 20: "5 MB",
		5<<30 + 1<<29: "5.5 GB", 3 << 40: "3 TB",
	} {
		if got := formatSize(size); got != want {
			t.Errorf("formatSize(%d) = %q, want %q", size, got, want)
		}
	}
	for secs, want := range map[int]string{
		0: "No expiration", 60: "1 minute", 3600: "1 hour", 43200: "12 hours", 86400: "1 day", 31536000: "365 days",
	} {
		if got := expirationText(secs); got != want {
			t.Errorf("expirationText(%d) = %q, want %q", secs, got, want)
		}
	}
	at := time.Date(2027, 2, 1, 9, 5, 0, 0, time.Local)
	if got := dateText(at); got != "1 February 2027 at 09:05" {
		t.Errorf("dateText = %q", got)
	}
	for _, tt := range []struct {
		d    transfer.Download
		want string
	}{
		{transfer.Download{Phase: transfer.Downloaded, OnDisk: 1, Folder: "F"}, `"T" has been downloaded: 1 file in F`},
		{
			transfer.Download{Phase: transfer.DownloadCancelled, OnDisk: 1, Files: 3, Folder: "F"},
			`The download of "T" was cancelled. 1 complete file out of 3 was kept in F`,
		},
		{
			transfer.Download{Phase: transfer.DownloadCancelled, OnDisk: 2, Files: 3, Folder: "F"},
			`The download of "T" was cancelled. 2 complete files out of 3 were kept in F`,
		},
	} {
		tt.d.Title = "T"
		if got := describeDownload(tt.d).Text; got != tt.want {
			t.Errorf("download = %q, want %q", got, tt.want)
		}
	}
	for n, want := range map[int]string{1: "One file could not be sent.", 3: "3 files could not be sent."} {
		if got := UnsentNotice(unsent.Batch{Saved: n}); !strings.HasPrefix(got, want) || !strings.Contains(got, `"Unsent"`) {
			t.Errorf("UnsentNotice(%d) = %q", n, got)
		}
	}
}

func TestFrenchFormats(t *testing.T) {
	for size, want := range map[int64]string{0: "0 octet", 1: "1 octet", 2: "2 octets", 1536: "1,5 Ko", 3 << 40: "3 To"} {
		if got := formatSize(size); got != want {
			t.Errorf("formatSize(%d) = %q, want %q", size, got, want)
		}
	}
}

// texts adds to out every string of v, however deep, but the ones of the
// fields that are not shown.
func texts(v reflect.Value, out *[]string) {
	switch v.Kind() {
	case reflect.String:
		if v.String() != "" {
			*out = append(*out, v.String())
		}
	case reflect.Pointer:
		if !v.IsNil() {
			texts(v.Elem(), out)
		}
	case reflect.Slice:
		for i := range v.Len() {
			texts(v.Index(i), out)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			texts(v.MapIndex(k), out)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			switch v.Type().Field(i).Name {
			case "ID", "Screen", "Tone", "Step", "ErrorField", "Key", "Section", "Kind", "Values":
			default:
				texts(v.Field(i), out)
			}
		}
	default:
	}
}

// statuses are the states of the agent, with each problem and each activity.
func statuses() []agent.Status {
	var all []agent.Status
	problems := []agent.Problem{agent.NoProblem, agent.ProblemInternal}
	for p := range problemTexts {
		problems = append(problems, p)
	}
	for _, noMount := range []bool{false, true} {
		for _, state := range []agent.State{
			agent.Disconnected, agent.Locked, agent.Mounted, agent.Ready, agent.Offline, agent.Error,
		} {
			for _, p := range problems {
				all = append(all, agent.Status{State: state, Problem: p, NoMount: noMount, Account: "a@x.test", WebURL: "u"})
			}
			all = append(all, agent.Status{
				State: state, Problem: agent.ProblemOtherKeyring, LoginProblem: agent.ProblemLoginDenied, NoMount: noMount,
			})
			for _, a := range []agent.Activity{
				agent.WaitingLogin, agent.Starting, agent.Unlocking, agent.Mounting, agent.Unmounting,
			} {
				all = append(all, agent.Status{State: state, Activity: a, NoMount: noMount})
			}
		}
	}

	return all
}

// transfers are the steps of a transfer, with each failure.
func transfers() []transfer.Snapshot {
	secret := transfer.Result{Link: "l", Passphrase: "p", Recipients: 2}
	draft := transfer.Snapshot{
		Waiting: 2, Items: []transfer.Item{{Name: "n", Dir: true, Files: 2, Size: 1536}},
	}
	for range maxShownSkipped + 2 {
		draft.Skipped = append(draft.Skipped, transfer.Skipped{Name: "n", Reason: transfer.SkipLink})
	}
	for i, r := range []transfer.Reason{
		transfer.SkipUnreadable, transfer.SkipSpecial, transfer.SkipName, transfer.SkipEmpty, transfer.SkipRoot, "?",
	} {
		draft.Skipped[i].Reason = r
	}
	all := []transfer.Snapshot{
		{},
		draft,
		{Phase: transfer.Sending},
		{Phase: transfer.Sending, SentBytes: 1, TotalBytes: 2048},
		{Phase: transfer.Sending, Cancelling: true},
		{Phase: transfer.Sent, Result: &secret},
		{Phase: transfer.Sent, Result: &transfer.Result{Recipients: 1}},
		{Phase: transfer.Sent, Result: &transfer.Result{Passphrase: "p"}, Waiting: 1},
	}
	problems := []transfer.Problem{
		transfer.ProblemInternal, transfer.ProblemRecipient, transfer.ProblemTooManyRecipients, transfer.ProblemTitle,
		transfer.ProblemTooLarge, transfer.ProblemFile, transfer.ProblemFileReplaced, transfer.ProblemFileChanged,
	}
	for p := range failureTexts {
		problems = append(problems, p)
	}
	for _, p := range problems {
		for _, f := range []transfer.Failure{{Problem: p, Name: "n"}, {Problem: p, Name: "n", Max: 5}} {
			all = append(all, transfer.Snapshot{Failure: &f})
		}
	}

	return append(all, transfer.Snapshot{Failure: &transfer.Failure{Problem: transfer.ProblemFile}})
}

// listProblems are the problems of the lists, of an opening and of a download.
var listProblems = []transfer.Problem{
	"", transfer.ProblemInternal, transfer.ProblemUnreachable, transfer.ProblemSession, transfer.ProblemForbidden,
	transfer.ProblemUpgrade, transfer.ProblemGone, transfer.ProblemNotActive, transfer.ProblemNoKey,
	transfer.ProblemKeyChanged, transfer.ProblemKeyMismatch, transfer.ProblemPassphrase, transfer.ProblemDiskFull,
	transfer.ProblemWrite, transfer.ProblemContent, transfer.ProblemName,
}

// sentViews are the screens of the sent transfers.
func sentViews(now time.Time) []View {
	past, next := now.Add(-time.Hour), now.Add(time.Hour)
	var items []transfer.Listed
	for _, status := range []transfer.Status{
		transfer.StatusActive, transfer.StatusPending, transfer.StatusDisabled, transfer.StatusExpired,
		transfer.StatusError, transfer.StatusDeleted, "?",
	} {
		for _, expires := range []*time.Time{nil, &past, &next} {
			items = append(items, transfer.Listed{ID: "1", Status: status, Created: past, Expires: expires})
		}
	}
	views := []View{DescribeSent(readyStatus, transfer.SentSnapshot{}, now)}
	for _, p := range listProblems {
		for _, done := range []transfer.Done{transfer.LinkGiven, transfer.Disabled, transfer.Enabled} {
			for _, asking := range []string{"", "1"} {
				views = append(views, DescribeSent(readyStatus, transfer.SentSnapshot{
					Loaded: true, More: true, Items: items, Problem: p, Asking: asking,
					Notice: transfer.SentNotice{ID: "1", Done: done, Problem: p},
				}, now))
			}
		}
	}

	return append(views, DescribeSent(readyStatus, transfer.SentSnapshot{Loaded: true, More: true, Items: items}, now),
		DescribeSent(readyStatus, transfer.SentSnapshot{Loaded: true}, now),
		DescribeSent(agent.Status{State: agent.Disconnected}, transfer.SentSnapshot{}, now))
}

// receivedViews are the screens of the received transfers and of a download.
func receivedViews(now time.Time) []View {
	past := now.Add(-time.Hour)
	sender := transfer.Sender{Name: "Al", Email: "a@x"}
	files := make([]transfer.ReceivedFile, maxShownFiles+2)
	files[0], files[1].Unreadable = transfer.ReceivedFile{Name: "a.lnk"}, true
	items := []transfer.Listed{
		{Status: transfer.StatusActive, Created: past}, {Status: transfer.StatusActive, Expires: &past, Sender: sender},
	}
	snapshots := []transfer.ReceivedSnapshot{
		{},
		{Loaded: true},
		{Loaded: true, More: true, Items: items},
		{Opened: &transfer.Opened{}},
		{Opened: &transfer.Opened{Loaded: true, MessageUnreadable: true}},
		{Opened: &transfer.Opened{Loaded: true, Files: files}},
		{Opened: &transfer.Opened{NeedKey: true, Unlocking: true}},
		{Download: &transfer.Download{TotalBytes: 2048}},
		{Download: &transfer.Download{Cancelling: true}},
		{Download: &transfer.Download{Phase: transfer.Downloaded, OnDisk: 2, Unmarked: 1, Folder: "F"}},
		{Download: &transfer.Download{Phase: transfer.Downloaded, OnDisk: 2, Unmarked: 2, Folder: "F"}},
		{Download: &transfer.Download{Phase: transfer.DownloadCancelled, OnDisk: 1, Files: 3, Folder: "F"}},
	}
	for _, p := range listProblems {
		snapshots = append(snapshots,
			transfer.ReceivedSnapshot{Problem: p},
			transfer.ReceivedSnapshot{Opened: &transfer.Opened{Problem: p}},
			transfer.ReceivedSnapshot{Opened: &transfer.Opened{NeedKey: true, KeyProblem: p}},
			transfer.ReceivedSnapshot{Download: &transfer.Download{Phase: transfer.DownloadFailed, Problem: p}})
	}
	views := []View{
		DescribeReceived(agent.Status{State: agent.Disconnected}, transfer.ReceivedSnapshot{}, now), DescribeQuitDownload(),
	}
	for _, s := range snapshots {
		views = append(views, DescribeReceived(readyStatus, s, now))
	}

	return views
}

// everyText returns what the interface can show, as far as the view model goes,
// in the current language.
func everyText() []string {
	var out []string
	add := func(what ...any) {
		for _, v := range what {
			texts(reflect.ValueOf(v), &out)
		}
	}
	overlays := []Overlay{
		NoOverlay, ConfirmLogout, BusyLogout, SettingsOverlay, BusyRemount, BusyQuit, TransferOverlay, ConfirmQuitTransfer,
		QuitUncleaned, LogoutUncleaned, ConfirmQuit, TransfersOverlay,
		BusyLogout | OverlayLocal, BusyRemount | OverlayLocal, BusyQuit | OverlayLocal,
	}
	for _, st := range statuses() {
		for _, overlay := range overlays {
			v := WithDownload(DescribeWindow(st, overlay, transfer.Snapshot{}, NothingCopied), overlay, true)
			add(v, WithUnsent(v, overlay, unsent.State{Files: true}), WithUnsent(v, overlay, unsent.State{Files: true, Held: 1}))
		}
		add(Tooltip(st), AttentionNotice(st), MenuEntries(st, transfer.Snapshot{}))
	}
	for _, tr := range transfers() {
		for _, overlay := range overlays {
			for _, copied := range []Copied{NothingCopied, LinkCopied, PassphraseCopied} {
				add(DescribeWindow(readyStatus, overlay, tr, copied))
			}
		}
		add(ConfirmReloginText(readyStatus, tr), ConfirmReloginText(agent.Status{}, tr), MenuEntries(readyStatus, tr),
			DescribeWindow(agent.Status{State: agent.Disconnected}, TransferOverlay, tr, NothingCopied))
	}
	now := time.Now()
	add(sentViews(now), receivedViews(now))

	form := NewSettingsForm(settings.Defaults(), "spool")
	form.Defaults = nil
	add(form, form.WithoutMount())
	for _, k := range []settings.ErrorKind{
		settings.ErrRange, settings.ErrNotNumber, settings.ErrDurationMin, settings.ErrDurationZero,
		settings.ErrDurationSpan, settings.ErrNotDuration, settings.ErrURL, settings.ErrPatternBroad, settings.ErrPattern,
		settings.ErrDrive, settings.ErrPath, "?",
	} {
		add(fieldErrorText(settings.FieldError{Kind: k, Min: "1", Max: "2", Value: "v"}))
	}
	for _, n := range []int{1, 2} {
		add(UnsentNotice(unsent.Batch{Saved: n, Held: n, Exposed: n, Unchanged: n}))
	}
	for _, e := range []transfer.Event{transfer.Succeeded, transfer.Failed, transfer.Interrupted} {
		add(TransferNotice(e, false), DownloadNotice(e, false))
	}
	add(describeRecipients(nil, false))
	for _, p := range listProblems {
		add(describeMembers(transfer.Found{Problem: p}))
	}
	add(MountedNotice("R:"), ReadyNotice.String(), DriveTaken("R:"))

	return out
}

// notEnglish is French, or its spaces before the punctuation.
var notEnglish = regexp.MustCompile(`(?i)[àâçéèêëîïôûùœ«»\x{00A0}\x{202F}]| [:;?!]|` +
	`(^|[^\pL])([ldnsc]'[aeiouh]|le|la|les|des|du|une|est|pas|vous|votre|vos|pour|dans|sur|avec|ou|et|aux)($|[^\pL])`)

func TestEveryScreenInBothLanguages(t *testing.T) {
	french := everyText()
	inEnglish(t)
	english := everyText()
	if len(french) != len(english) || len(english) < 1000 {
		t.Errorf("%d texts in French, %d in English", len(french), len(english))
	}
	seen := map[string]bool{}
	for _, text := range append(french, english...) {
		if strings.Contains(text, "%!") || strings.Contains(text, "  ") {
			t.Errorf("badly made: %q", text)
		}
	}
	for _, text := range english {
		if !seen[text] && notEnglish.MatchString(text) {
			t.Errorf("not in English: %q", text)
		}
		seen[text] = true
	}
	// A tooltip holds 127 characters.
	for _, st := range statuses() {
		if n := len([]rune(Tooltip(st))); n > 127 {
			t.Errorf("tooltip %q: %d characters", Tooltip(st), n)
		}
	}
}

// TestEnglishWithoutTheDrive is TestNoMountTextsNameNoDrive in English.
func TestEnglishWithoutTheDrive(t *testing.T) {
	inEnglish(t)
	TestNoMountTextsNameNoDrive(t)
	for _, f := range NewSettingsForm(settings.Defaults(), "").WithoutMount().Fields {
		if low := strings.ToLower(f.Label + f.Hint); strings.Contains(low, "drive") || strings.Contains(low, "passphrase") {
			t.Errorf("field %s: %q, %q", f.Key, f.Label, f.Hint)
		}
	}
}
