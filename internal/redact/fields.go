package redact

var Fields = map[string]Policy{
	"run":         Keep, // the four-character name for one invocation
	"command":     Keep, // the command path, without its arguments
	"flags":       Keep, // the names of the flags that were set, never their values
	"version":     Keep,
	"revision":    Keep,
	"go":          Keep,
	"platform":    Keep,
	"install":     Keep, // how this binary arrived: release, go install, unknown
	"profile":     Keep, // the user's own word for one account, validated to be one
	"exit":        Keep,
	"panic":       Text,   // the value a panic carried
	"stack":       Text,   // the goroutine's stack at the panic
	"tty":         Keep,   // whether the answer was going to a terminal
	"color":       Keep,   // whether the answer was painted
	"term":        Keep,   // the terminfo name the terminal calls itself
	"colorterm":   Keep,   // what the terminal advertises about colour depth
	"width":       Keep,   // the column budget the output was laid out against
	"output":      Keep,   // text, json, yaml
	"zone":        Keep,   // an IANA zone name, which names a region and not a person
	"error":       Text,   // the chain of what was being attempted, and what stopped it
	"duration":    Keep,   // how long the run took, in milliseconds
	"reason":      Keep,   // one of a fixed set of words, declared where it is raised
	"format":      Keep,   // an attestation statement format, from WebAuthn's closed set
	"kind":        Keep,   // the singular noun for what a skip was about
	"app":         Keep,   // which app an index belongs to: mail, drive or calendar
	"state":       Keep,   // a number Proton reports a state by, from its own closed set
	"ref":         Handle, // the thing a skip was about, whatever kind it is
	"unsubscribe": Keep,
	"path":        Route, // an API path

	"count":  Keep,
	"hidden": Keep, // how many things were left out for being hidden: directory entries, vaults
	"limit":  Keep, // how many of them one request may carry
	"opened": Keep,
	"cards":  Keep, // which cards one write carried: signed, encrypted+signed

	"method":      Keep,
	"status":      Keep,
	"code":        Keep, // the reason Proton named for an answer, from its own numbered set
	"bytes":       Keep,
	"duration_ms": Keep,
	"wait_ms":     Keep,
	"attempt":     Keep,
	"dry_run":     Keep,
	"reached":     Keep, // whether a failed request had been written in full
	"answered":    Keep, // how many items a batch answer accounted for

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

	"calendar":   Handle,
	"invitation": Handle,
	"item":       Handle,
	"link":       Handle,
	"parent":     Handle,
	"share":      Handle,
	"vault":      Handle,
	"volume":     Handle,

	"share_type":       Keep, // which sort of share it is, as Proton numbers them
	"shares_computers": Keep,
	"shares_files":     Keep,
	"shares_photos":    Keep,

	"signer": Address,
	"result": Keep, // a signature verdict: ok, not verified, no signer
}
