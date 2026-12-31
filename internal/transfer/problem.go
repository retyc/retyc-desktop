package transfer

import (
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/auth"
)

// Problem is why a transfer cannot be sent, for the interface to explain. It
// is the only part of a Failure that may be logged.
type Problem string

// The problems of a transfer.
const (
	// ProblemEmpty: nothing to send.
	ProblemEmpty Problem = "empty"
	// ProblemAdding: files are still being added.
	ProblemAdding Problem = "adding"
	// ProblemRecipient: an address is not valid (Failure.Name).
	ProblemRecipient Problem = "recipient"
	// ProblemTooManyRecipients: more than Failure.Max.
	ProblemTooManyRecipients Problem = "too-many-recipients"
	// ProblemTooManyExternals: too many recipients without an account.
	ProblemTooManyExternals Problem = "too-many-externals"
	// ProblemRecipientKind: a recipient is not the account of a person.
	ProblemRecipientKind Problem = "recipient-kind"
	// ProblemRecipientRefused: a rule of the organization refuses a recipient.
	ProblemRecipientRefused Problem = "recipient-refused"
	// ProblemAccountRequired: the organization only allows recipients who
	// have an account and a key, which rules out a passphrase.
	ProblemAccountRequired Problem = "account-required"
	// ProblemTitle: the title is longer than Failure.Max characters.
	ProblemTitle Problem = "title"
	// ProblemExpiration: the expiration is not allowed.
	ProblemExpiration Problem = "expiration"
	// ProblemTooLarge: the files are over the size of a transfer
	// (Failure.Max, 0 when unknown).
	ProblemTooLarge Problem = "too-large"
	// ProblemStorage: the storage of the account is full.
	ProblemStorage Problem = "storage"
	// ProblemNotInPlan: the plan has no transfer.
	ProblemNotInPlan Problem = "not-in-plan"
	// ProblemQuota: the number of transfers of the plan is reached.
	ProblemQuota Problem = "quota"
	// ProblemTooSlow: the server gave up a transfer not complete after 4
	// hours.
	ProblemTooSlow Problem = "too-slow"
	// ProblemGone: the server has no longer the transfer (list only).
	ProblemGone Problem = "gone"
	// ProblemNotActive: the transfer changed on the server since it was listed
	// (list only).
	ProblemNotActive Problem = "not-active"
	// ProblemPassphrase: the passphrase does not unlock the key (reception only,
	// as the next ones).
	ProblemPassphrase Problem = "wrong-passphrase"
	// ProblemKeyChanged: the key was locked again since the transfer was opened.
	ProblemKeyChanged Problem = "key-changed"
	// ProblemKeyMismatch: the transfer was not encrypted for the key of the user.
	ProblemKeyMismatch Problem = "key-mismatch"
	// ProblemDiskFull: the files do not fit on the disk.
	ProblemDiskFull Problem = "disk-full"
	// ProblemContent: the files of a received transfer are not those listed.
	ProblemContent Problem = "content"
	// ProblemWrite: the folder cannot be created or written.
	ProblemWrite Problem = "write"
	// ProblemName: a file cannot be written because of its name.
	ProblemName Problem = "name"
	// ProblemFile: a file cannot be read any more (Failure.Name).
	ProblemFile Problem = "file"
	// ProblemFileChanged: a file changed while it was sent (Failure.Name).
	ProblemFileChanged Problem = "file-changed"
	// ProblemFileReplaced: the path of a file names another one than the one
	// added (Failure.Name).
	ProblemFileReplaced Problem = "file-replaced"
	// ProblemNoKey: the account has no active key.
	ProblemNoKey Problem = "no-key"
	// ProblemSession: the user is not logged in, or not any more.
	ProblemSession Problem = "session"
	// ProblemForbidden: the API refuses the account.
	ProblemForbidden Problem = "forbidden"
	// ProblemUpgrade: the API refuses this version.
	ProblemUpgrade Problem = "upgrade-required"
	// ProblemUnreachable: the API cannot be reached, or does not answer well.
	ProblemUnreachable Problem = "unreachable"
	// ProblemRefused: the API refuses the transfer for another reason.
	ProblemRefused Problem = "refused"
	// ProblemInternal: anything else.
	ProblemInternal Problem = "internal"
)

// Failure is a Problem with what the screen shows of it.
type Failure struct {
	Problem Problem
	// Name is the file or the address at fault: never logged.
	Name string
	// Max is the limit passed (bytes, characters, recipients).
	Max int64
}

// problemCodes are the refusals of the API by their code
// (goapi/internal/share/errors.go and organization).
var problemCodes = map[string]Problem{
	"TOO_MANY_EXTERNAL_RECIPIENTS": ProblemTooManyExternals,
	"RECIPIENT_SERVICE_ACCOUNT":    ProblemRecipientKind,
	"RECIPIENT_MACHINE_ACCOUNT":    ProblemRecipientKind,
	"RECIPIENT_DOMAIN_BLACKLISTED": ProblemRecipientRefused,
	"LABEL_RECIPIENT_NOT_MEMBER":   ProblemRecipientRefused,
	"LABEL_RECIPIENT_DOMAIN":       ProblemRecipientRefused,

	"ANONYMOUS_TRANSFERS_DISABLED":    ProblemAccountRequired,
	"ACCOUNTLESS_RECIPIENTS_DISABLED": ProblemAccountRequired,

	"EXPIRATION_NOT_ALLOWED":    ProblemExpiration,
	"LABEL_EXPIRATION_EXCEEDED": ProblemExpiration,

	"SHARE_SIZE_EXCEEDED":   ProblemTooLarge,
	"STORAGE_EXCEEDED":      ProblemStorage,
	"TRANSFERS_NOT_IN_PLAN": ProblemNotInPlan,
	"SHARES_LIMIT":          ProblemQuota,
	"SHARE_QUOTA_EXCEEDED":  ProblemQuota,
	"SHARE_NOT_PENDING":     ProblemTooSlow,
	"SHARE_ON_ERROR":        ProblemUnreachable,
	"CHUNK_UPLOAD_FAILED":   ProblemUnreachable,
}

// classify returns the problem of an error of the core, whose text names
// files and is never kept.
func classify(err error) Problem {
	if he, ok := errors.AsType[*api.HTTPError](err); ok {
		return classifyHTTP(he)
	}
	var (
		pe *fs.PathError
		re *auth.RefreshError
		ne net.Error
		ue *url.Error
	)
	switch {
	case errors.Is(err, auth.ErrTokenStore):
		return ProblemInternal
	case errors.Is(err, auth.ErrNoToken), errors.Is(err, auth.ErrNoRefreshToken):
		return ProblemSession
	case errors.As(err, &re):
		if re.Code != "" && auth.IsPermanent(err) {
			return ProblemSession
		}

		return ProblemUnreachable
	case errors.As(err, &pe):
		return ProblemFile
	case errors.As(err, &ue), errors.As(err, &ne):
		return ProblemUnreachable
	}

	return ProblemInternal
}

func classifyHTTP(he *api.HTTPError) Problem {
	if p, ok := problemCodes[he.Code]; ok {
		return p
	}
	switch {
	case he.Status == http.StatusUnauthorized:
		return ProblemSession
	case he.Status == http.StatusForbidden:
		return ProblemForbidden
	case he.Status == http.StatusUpgradeRequired:
		return ProblemUpgrade
	case he.Status == http.StatusTooManyRequests, he.Status == http.StatusRequestTimeout,
		he.Status >= http.StatusInternalServerError:
		return ProblemUnreachable
	}

	return ProblemRefused
}
