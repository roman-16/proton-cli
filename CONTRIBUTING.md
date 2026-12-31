# Contributing

proton-cli is written by its maintainer. Pull requests are turned off, so the way to shape it is an issue:

- **A bug** - [report it](https://github.com/roman-16/proton-cli/issues/new?template=bug.yml) with the output of `proton report`.
- **Something it should do** - [request it](https://github.com/roman-16/proton-cli/issues/new?template=feature.yml). Describe the task. Anything you found out about how Proton's web client does it belongs in the same issue.
- **A question or an idea** - [Discussions](https://github.com/roman-16/proton-cli/discussions).
- **A security issue** - privately, through [`SECURITY.md`](SECURITY.md).

The rest of this file is how the code is built and tested.

## Scope

proton-cli mirrors what Proton's **web clients and desktop apps** let a user do. If an action isn't possible in one of Proton's official apps, it doesn't belong here, even when an API endpoint for it exists. Parity with Proton's apps beats API completeness.

## Design rules

These hold across every command. `internal/cli/conformance_test.go` checks most of them; the rest are checked in review.

- **One flag name, one meaning.** `--to` is a mail recipient, `--into` a container on Proton's side, `--dest` a local path, `--force` overwriting a local file, `--all` everything in scope. A new shared flag is declared in `kit.Flags`, in `internal/cli/kit/flags.go`. Only the root owns single-letter forms, and there are five: `-p`, `-o`, `-n`, `-q`, `-y`.
- **A password is never a flag value.** `argv` is readable through `ps` and survives in shell history and unit files, so a secret comes from `--password-file` or `--secret-file NAME=FILE`, either of which reads standard input when the path is `-`. A value read from a file loses one trailing line break and nothing else, and standard input carries one value per run: a second comes from a path, `<(…)` included, never from a framing of several values on one stream. A password chosen for somebody else gets its own name (`--link-password-file`, `--eo-password-file`) and is bounded here, not by the server.
- **Three spellings of none.** A flag whose value can carry the word takes it (`--expires never`); a flag naming a state takes `--no-x`; a value that cannot carry the word, such as text or a password read from a file, gets `--clear-x` beside the flag it clears, or beside the `--secret-file` NAME that sets it.
- **The confirmation policy resolves strictest-wins.** Every other setting takes the nearest source; a `deny` cannot be lifted from the command line, so no policy can make proton less careful than it is unconfigured.
- **The confirmation policy covers what a command does in another app.** Each such act is declared in `kit.Reaches` as the command that does it on its own, and the policy answers for that command. Reading how mail to or from an address is protected is exempt - the trusted key a send looks up in a contact, the mail settings behind a contact's encryption, the forwardings a change to an address key would pause - because blocking it would act without a protection or a warning somebody relies on.
- **A draft's ID is what identifies a send.** Proton takes neither an idempotency key nor an expected version with one, so `--if-version` is compared here, once when the draft is loaded and once right before the send.
- **A long mail listing continues from its last row, never by page number.** Rows move up while a folder is read, and a page number then skips one.
- **A count is exact.** The number in a confirmation or a dry run is the number of things that will happen: a filter matching a folder and its contents selects the folder alone, a bulk verb acts on the IDs its selection resolved and reports what landed, and a series with no end has no occurrence count rather than a capped one. A walk through Proton's pages that reaches its stop fails the command rather than answering short.
- **A page size is the user's, not Proton's.** `--limit N` yields N rows whatever the endpoint serves per page, `0` yields everything, and the same word caps a bulk verb. A collection Proton hands over whole answers whole unless a page was asked for: the rows are already here, so cutting them uninvited discards what the request fetched. A cap never cuts what was named: more references than `--limit` are refused before anything is asked, and a selection a filter filled to the cap acts and says more may exist.
- **Times are read against one named zone**, settled once per run from `--zone`, `TZ`, the file or the system. A wall-clock reading that names two instants or none is refused with the offset form that settles it.
- **A name out of the account reaches an error only through `errs.Naming`.** Every other value a message picks up has a shape - an address, an ID, a path - and `internal/redact` finds it again wherever the message ends up. What somebody called a vault item or a file has none: it is words, and nothing can pick it back out of a finished sentence. So the name travels beside the error rather than only inside it, which is what lets the reader be told which of their things failed while the log `proton report` hands over says `<name>`. A message written for a person is free to name an address, because the file that shares it rewrites the sentence on its way out and the screen does not.
- **A listing carries no secret.** Only `items get`, `revisions get`, `links get` and `pass export` decrypt secret fields, and `access-tokens create` and `smtp-tokens create` are the two moments a token is in the clear; a list row is a type that cannot hold one.
- **An address's key list changes only the way Proton's clients change it.** Every change to an address key - generating one, importing one, bringing a locked one back from a copy, making one primary, marking one obsolete or compromised, deleting one - is published with the list Proton serves edited the one way its clients edit it for that change: a key named first as the new primary or last as one that reads, the primary moved, one entry's flags set, or one entry dropped. Turning end-to-end encryption on or off flips `FLAG_EMAIL_NO_ENCRYPT` on every entry, and a key a forwarder derived is published with the list re-signed unchanged, since a list never names one. The served list is checked against the keys the account holds before anything is edited, a list is composed only for an address with no key in use, and it is signed by the keys that are primary once the change lands. A key made or imported is read back before the command reports success.
- **A credential proton writes leaves as a verifier, and a key it re-locks is the key that was there.** Four are written: the Pass extra password, the account password, the second password, and the bytes behind a recovery phrase. Each goes to Proton as an SRP verifier and never as itself. Two of them also re-lock the user keys - `keys.Relock` for a password, `keys.NewRecoveryPhrase` for a second copy under the phrase - and neither touches the key material, the address keys, whose tokens no password enters, or a key a reset left shut. An account whose address keys predate that move, and an administrator whose organization key is locked with their password, are refused rather than left half-moved: both have something a change here would leave behind, and neither failure is one anybody can put right.
- **Every key this build writes has one shape**, `keys.Generation` and `keys.LockAndArmor`: an EdDSA primary over Curve25519, SHA-512 signatures, AES-256 and SHA-512 preferences, armour with no headers, and Proton's clock rather than the machine's. Proton refuses keys that differ from what its own clients write over choices the standard calls equivalent, so a new key goes through them rather than through a library's defaults.
- **A change that may have reached Proton is neither repeated nor undone.** A request that cannot be repeated and failed after it was written in full exits `9`, and a send that ends that way keeps its message rather than deleting what may already have gone out.
- **Whatever changes what a guest outside Proton sees is emailed to them**, because their calendar learns of it no other way. A cancellation goes out before the event is deleted, since a deleted event can't be announced again.
- **`--onwards` refuses a series with guests**, because a split makes a second event, and Proton's own clients offer none.
- **A series that only ends earlier or later keeps the changes made to single dates**, where the web client drops them, because every date still in the series is the date the change was made to.
- **A change to a whole series reaches an edited date only where that date still has the series' value**, where the web client overwrites it, because what was set on one date was set on purpose.
- **A split keeps each cancellation on its side of the cut**, where the web client drops them from the new series: a date somebody cancelled stays cancelled, and one the new times cannot carry is named among the changes dropped.
- **A sync judges each side against its own record of when both last agreed.** It keeps that record per sync rather than reading the Drive index, which holds the encrypted size and no checksum, and which `index watch` locks for as long as it runs.
- **A sync removes nothing for good.** What goes on one side goes to a trash on the other, and a folder that is missing or no longer mounted stops its sync rather than reading as deleted. There is no threshold on how much a sync may remove, as in Dropbox and Google Drive.
- **`drive sync watch` is the one watch that counts as a change** for the confirmation policy, through `kit.Changes`: its verb reads, and it uploads and trashes.
- **The reference is generated** from the tree, and the guides are written by hand in files of their own, so a page is never half of each.

## Getting set up

The repository uses [devbox](https://www.jetify.com/devbox) and [direnv](https://direnv.net/) to pin the toolchain:

```bash
git clone https://github.com/roman-16/proton-cli.git
cd proton-cli
direnv allow      # or: devbox shell
```

Without devbox you need Go 1.27.3 or newer, plus `actionlint`, `bun`, `charm-freeze`, `dprint`, `golangci-lint`, `goreleaser`, `govulncheck`, `just`, `protoc`, `protoc-gen-go` and `shellcheck` for the tasks below.

## Everyday commands

`just --list` is the full set. The ones you'll reach for:

```bash
go build ./cmd/proton  # quick build
just build             # release-shaped binary
just run -- mail messages list
just lint              # format, regenerate, and check everything; run before every commit
just test-fast         # everything decidable without Proton
just test-race         # the same under the race detector, which needs a C compiler
just docs              # regenerate the command reference from the tree
just golden            # update the pinned bytes of every response and help screen
just snapshot          # every release artifact, without publishing
just demo              # regenerate the README demo images
just web-dev           # serve the documentation site while you edit the pages
just update            # move every dependency and tool to the latest version
```

`just lint` has to pass with no findings, and has to leave the tree clean. It regenerates the command reference, formats every file [dprint](https://dprint.dev) covers as `dprint.json` says, builds the documentation site, and checks the workflows, the release configuration, the shell scripts and the Go, so a stale generated file fails the same way a lint finding does. CI runs the same recipe.

## Documentation

`docs/` is written twice over, on purpose.

**The guides are prose somebody wrote, task by task.** An app's guide is the `README.md` of its directory: `docs/mail/README.md` is the Mail guide, published at `/mail/`. The pages under `docs/using/`, `docs/help/` and `docs/about/` are written by hand too.

**The reference is generated** by `just docs` from the command tree. Inside an app's directory, every markdown file except `README.md` is generated, one per collection: `docs/mail/messages.md` documents `proton mail messages`, and `proton mail messages send` is published at `/mail/messages/#send`, so a URL reads like the command that leads to it.

Never edit a generated file. Change the command's `Short`, `Long`, flag usage or entry in `internal/cli/examples.go` and regenerate.

The two never share a file. A page that is half prose and half generated cannot be regenerated, which is how a generated section comes to be edited by hand and then silently overwritten.

**What an AI agent reads is written both ways too.** `proton skill` prints it: the contract is `internal/cli/skill.md`, prose with the same standing as a command's `Long`, and the map of where every command lives comes off the tree. It is printed rather than committed, so it describes the build in front of the reader. `just golden` updates the bytes the test pins, and that diff is the review.

### How to write it

The writing rules are the `user-docs` skill, [`.agents/skills/user-docs/SKILL.md`](.agents/skills/user-docs/SKILL.md). It is written for an agent and holds for a person: what the reader wants, which page owns which topic, what never goes into a user-facing page, and how a command and its output are shown. Read it before writing a guide, a `Long`, or an example.

Why a design is the way it is belongs in the commit message and, when contributors must keep it, under [Design rules](#design-rules). A user-facing page states what the tool does and refuses, never why.

A help screen and a reference page agree about where a command is documented because `kit.Reference` answers for both. Adding a command therefore documents it in three places at once, and none of them by hand.

[The site](https://proton-cli.lerchster.dev) is `docs/` rendered. The pages stay plain markdown that reads on GitHub, and `web/scripts/import-docs.ts` derives what a site needs from what a page already has: the title from its heading, the description from its lead paragraph, and absolute links from the relative ones. So a page is edited in `docs/` and nowhere else, and a push to `main` publishes it.

`just web` builds it the way CI does, which type-checks the site and fails on a link that goes nowhere. `just web-dev` serves it while you write.

The site is published from its own repository because GitHub gives a repository one Pages site, and this one's is [the APT repository](https://roman-16.github.io/proton-cli/). Keeping them apart is what stops a documentation change from reaching what `apt update` reads.

## Images

The terminal panel in the README is a recording of a real session, rendered with [freeze](https://github.com/charmbracelet/freeze). It records as `primary`, the same account the integration tests use, so it needs no credentials of its own:

```bash
just demo
```

[`scripts/terminal-demo/README.md`](scripts/terminal-demo/README.md) explains the pieces and the rules that keep the recording honest.

The card a link preview shows is `assets/og.svg`, hand-drawn, and `assets/og.png` is what it renders to - the only format the places a link gets pasted will draw. Edit the SVG and run `just og`; the site copies the PNG into place on every build. GitHub's own preview is a repository setting rather than a file, so the same PNG has to be uploaded there by hand.

## Tests

There are two tiers, and one thing separates them: **does answering the question need Proton.**

`just test-fast` is everything that does not - unit, golden, conformance, the rules the live suite is held to, and an offline suite that runs the real binary with no session and the API pointed at a dead port. No credentials, no network, about twenty seconds, safe to run any time. It runs in UTC and in Vienna time at once, so a test that depends on the machine's time zone fails here and not only on CI:

```bash
just test-fast
```

`just test` is that, then the suite under `tests/live` - **integration tests against the live Proton API**. They create and delete real data on three accounts and take about a quarter of an hour.

```bash
just test-one TestMailMessagesList   # a single live test
just test                            # every test there is
```

Nothing else decides a tier. A subscription is a property of an account, not of a question, so the tests that need one act as the paid account like any other and run in the same pass. There is no separate recipe, no build tag and no "this needs a plan" skip.

**All nine variables are required**, and the suite refuses to start rather than skipping what it cannot reach:

```bash
export PROTON_CLI_TEST_PRIMARY_USER=primary@proton.me        # never your own account
export PROTON_CLI_TEST_PRIMARY_PASSWORD=...
export PROTON_CLI_TEST_SECONDARY_USER=secondary@proton.me
export PROTON_CLI_TEST_SECONDARY_PASSWORD=...
export PROTON_CLI_TEST_SECONDARY_SECOND_PASSWORD=...
export PROTON_CLI_TEST_SECONDARY_EXTRA_PASSWORD=...
export PROTON_CLI_TEST_PAID_USER=...                         # a real account, see below
export PROTON_CLI_TEST_PAID_PASSWORD=...
export PROTON_CLI_TEST_EXTERNAL_RECIPIENT=you@example.com    # a mailbox outside Proton
```

`just login` signs every account in - it needs a terminal, because Proton may ask for a CAPTCHA and only a person can answer one - and `just seed` fills the two free ones.

The **secondary** account carries the modes nothing else would reach: it is in Proton's two-password mode, and its Pass is protected with an extra password. `PROTON_CLI_TEST_EXTERNAL_RECIPIENT` is required for the same kind of reason - encrypting to somebody with no Proton account, and emailing an invitation to an attendee with no Proton calendar, are branches no Proton account can enter.

The **paid** account is the one exception to "never your own": Proton gates a good deal of what the web clients offer behind a subscription, and buying a second one to test with is not a reasonable thing to ask. So it is a real account, under one rule - **a run has to be reversible.** Nothing seeds it, a test acts only on what it made, a handful of commands are refused outright, and the account is photographed before and after so anything left behind fails the run and is named.

It needs no setup. The one thing that outlives a run is a single Pass alias, which the first run makes and every run after reuses - an alias address cannot be un-minted, so the suite spends one for the life of the account rather than one per run, and `tests/rules` fails on a test that tries to make its own.

Where a feature cannot be exercised reversibly, it is not exercised: the auto-reply and single-item Pass sharing are declared gaps in `internal/cli/coverage_test.go` rather than tests.

Never point the primary or secondary at an account you care about. Credentials can go in a local `.env` file (see `.env.example`), which the devbox shell loads automatically.

Unit test files are named after the file they test (`size.go` → `size_test.go`). The live suite is one file per collection, named the way the command is: `mail_messages_test.go`, `pass_vaults_test.go`.

## Project layout

| Path | Contents |
| --- | --- |
| `cmd/proton/`, `cmd/proton-cli/` | Entry points, one per name the binary answers to |
| `internal/cli/` | Cobra command tree, help screens, flags, exit codes |
| `internal/cli/kit/` | The declared language: verbs, placeholders, shared flags, reference URLs |
| `internal/service/` | Per-product logic (mail, drive, calendar, contacts, pass) |
| `internal/proton/` | API client, request plumbing, error types |
| `internal/crypto/`, `internal/account/` | Key handling, SRP login, sessions |
| `internal/ui/` | Output formatting: tables, records, documents, JSON, YAML, progress |
| `tests/live/` | Live-API integration tests, one file per collection |
| `tests/` | Everything the suite is built from, and the rules it is held to - all of it decidable without Proton |
| `scripts/` | Command-reference and OpenAPI generators, installers, release helpers, README demo |
| `assets/` | Logo and the generated README demo images |
| `docs/` | User documentation: guides by hand, the command reference generated |
| `CHANGELOG.md` | What each version changed for the people using it, and the thing that releases it |

## Working with Proton's API

Proton's web client is the reference for endpoints, payload shapes, and crypto flows, except for Drive: its app calls `@protontech/drive-sdk`, which carries Proton's own OpenAPI for Drive. Put a current copy of each in `/tmp` to read:

```bash
just sources
```

`openapi.yaml` in the repository root is generated from both checkouts, Pass and Drive included. Regenerate it with:

```bash
just openapi
```

A weekly workflow does the same thing and commits when upstream changes. See [`scripts/README.md`](scripts/README.md).

## Commits

- Keep each commit to one focused change, and match the surrounding style.
- Run `just lint` and `just test-fast` before it lands.
- Add or adjust integration tests when you touch behaviour that they cover.
- Update the guides in `docs/` and, when it's user-facing, the README. Run `just docs` rather than editing a generated reference page.
- Leave [`CHANGELOG.md`](CHANGELOG.md) alone; its entries are written when a release is cut, from the commits that went into it. Write the commit message so the entry can be written from it.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:`, `build:`, …). Release notes are not generated from them: what a release says is written by hand in `CHANGELOG.md`, because a commit documents a step in the source and an entry documents a difference someone can feel.

## Releases

[`CHANGELOG.md`](CHANGELOG.md) is the release button. Add a version section to it in [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) form and push it to `main`; that is the whole of it. The version, the tag and the release notes all come from that one file, so shipping is a decision made once, in a diff, rather than a version typed into a form afterwards.

A section may open with `### Highlights` above the categories - the few bullets somebody skims to learn what the release is about, each restating an entry below it rather than adding to it. A release that amounts to bug fixes has none.

The section is written when the release is cut, from the commits since the last tag, so there is no `[Unreleased]` heading accumulating between releases and a commit that is not a release leaves the file untouched. That puts the whole of a release in one reviewable diff, and it puts the burden on commit messages, which is where the reasoning is while it is still fresh.

The **Release** workflow runs when CI passes on `main`, reads the newest version section, and stops there when a release for it is already published - which is what nearly every merge does, in seconds. Otherwise it tags and hands the section to GoReleaser as the release notes. The tag is pushed last on purpose: it is fetched by users, resolved by `go install`, and the version GoReleaser derives, so nothing that outlives a failed run happens until everything that can fail has passed. GoReleaser then builds every target, publishes the GitHub release, and updates the APT repository, AUR, Homebrew tap, winget, and npm.

Because the file decides and not the run, a release that fails partway through is finished by re-running the workflow: an existing tag is reused and its own commit released rather than whatever `main` has become, and a release already published is left alone. The APT repository is the **APT** workflow, which Release calls for the version it publishes and which is rebuilt from the published releases every time, so `gh workflow run apt.yml` publishes it again on its own once whatever stopped it is fixed. The file is held to its format by `just test-fast`, which is also what keeps the button safe: versions move one step at a time, so after 2.2.3 the file may say 2.2.4, 2.3.0 or 3.0.0 and nothing else, and a `[YANKED]` section is never republished.

`just notes` prints the version and the notes the current file would publish. `just snapshot` runs the same GoReleaser pipeline locally without publishing, so a packaging mistake surfaces before the tag rather than after it.

## Security

Please don't file security issues publicly. [`SECURITY.md`](SECURITY.md) has the private reporting channels.
