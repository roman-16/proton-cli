package redact

// Fields is every name a log record may carry an attribute under, and what may
// be written for it.
//
// It is the vocabulary of the diagnostic log, declared here the way the command
// vocabulary is declared in kit: closed, in one place, and checked. A log line
// using a name that is not in here does not compile past the conformance test,
// which is what turns "the log holds nothing sensitive" from a habit somebody
// has to keep into a property of the build.
//
// So the question to answer when adding a line is not "is this safe to log" but
// "what is the name for this, and what may be written for that name" - and the
// answer is written down where the next person can read it.
//
// It holds the names in use and no others. A name nothing writes is a decision
// nobody has had to make yet, and leaving it here to be found later is how a
// vocabulary comes to describe a program that no longer exists; the conformance
// test checks both directions for that reason.
var Fields = map[string]Policy{
	// ── the run itself ──
	"run":       Keep, // the four-character name for one invocation
	"command":   Keep, // the command path, without its arguments
	"flags":     Keep, // the names of the flags that were set, never their values
	"version":   Keep,
	"revision":  Keep,
	"go":        Keep,
	"platform":  Keep,
	"install":   Keep, // how this binary arrived: release, go install, unknown
	"profile":   Keep, // the user's own word for one account, validated to be one
	"exit":      Keep,
	"panic":     Text,   // the value a panic carried
	"stack":     Text,   // the goroutine's stack at the panic
	"tty":       Keep,   // whether the answer was going to a terminal
	"color":     Keep,   // whether the answer was painted
	"term":      Keep,   // the terminfo name the terminal calls itself
	"colorterm": Keep,   // what the terminal advertises about colour depth
	"width":     Keep,   // the column budget the output was laid out against
	"output":    Keep,   // text, json, yaml
	"zone":      Keep,   // an IANA zone name, which names a region and not a person
	"error":     Text,   // the chain of what was being attempted, and what stopped it
	"duration":  Keep,   // how long the run took, in milliseconds
	"reason":    Keep,   // one of a fixed set of words, declared where it is raised
	"format":    Keep,   // an attestation statement format, from WebAuthn's closed set
	"kind":      Keep,   // the singular noun for what a skip was about
	"app":       Keep,   // which app an index belongs to: mail, drive or calendar
	"state":     Keep,   // a number Proton reports a state by, from its own closed set
	"ref":       Handle, // the thing a skip was about, whatever kind it is
	// which of the three ways a mailing list offered to be left, from a closed
	// set - never the address or the link behind it
	"unsubscribe": Keep,
	"path":        Route, // an API path

	// ── counts, which describe a shape and never a person ──
	"count":  Keep,
	"hidden": Keep, // how many things were left out for being hidden: directory entries, vaults
	"opened": Keep,
	"cards":  Keep, // which cards one write carried: signed, encrypted+signed

	// ── the request ──
	"method":      Keep,
	"status":      Keep,
	"code":        Keep, // the reason Proton named for an answer, from its own numbered set
	"bytes":       Keep,
	"duration_ms": Keep,
	"wait_ms":     Keep,
	"attempt":     Keep,
	"dry_run":     Keep,

	// ── the account's shape, which is counts and never names ──
	"two_password":     Keep,
	"addresses":        Keep,
	"addresses_active": Keep,
	"user_keys":        Keep,
	"address_keys":     Keep,
	"keys_locked":      Keep, // how many keys a password reset left shut
	"keys_reactivated": Keep,
	"keys_resigned":    Keep, // how many of an address's earlier key lists were signed again
	"keys_unsupported": Keep, // how many come back only from a copy the account exported
	"volumes":          Keep, // how many volumes the account has

	// ── the things an account holds ──
	"calendar":   Handle,
	"invitation": Handle,
	"item":       Handle,
	"link":       Handle,
	"parent":     Handle,
	"share":      Handle,
	"vault":      Handle,
	"volume":     Handle,

	// ── restoring a volume a password reset locked ──
	"share_type":       Keep, // which sort of share it is, as Proton numbers them
	"shares_computers": Keep,
	"shares_files":     Keep,
	"shares_photos":    Keep,

	// ── who signed something ──
	"signer": Address,
	"result": Keep, // a signature verdict: ok, not verified, no signer
}
