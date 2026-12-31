# Agent Guidelines

## Project Context

This is an open-source CLI tool used by other people. All changes should consider:

- **Backwards compatibility** - consider impact on existing users when changing command syntax or flags, but don't let it block improvements
- **Cross-platform** - must work on Linux, macOS, and Windows (amd64 + arm64)
- **User-facing quality** - README, help text, and error messages should be clear and helpful
- **Distribution** - binaries are published as GitHub Releases via GoReleaser; users install by downloading a binary or via `go install`. A release is caused by `CHANGELOG.md`, see below
- **Nix flake** - the flake installs the release archives `flake.release.json` names and never builds the tree it sits in. The Release workflow's `flake` job points that file at GitHub's latest release on every run, not only on one that publishes, so a missed update catches up with the next green CI run on `main`
- **Release signing** - the `GPG_PRIVATE_KEY` secret signs both the APT repository and each release's `checksums.txt`, and its public half is embedded in `internal/selfmanage/release-key.asc` for `proton update`. Replacing the key means embedding the new one, and binaries built before that can no longer update themselves

## Feature Scope

proton-cli mirrors what **Proton's web clients and desktop apps let a user do**, not every endpoint the API exposes. If an action isn't something a user can do in one of Proton's official apps - the web UI, or a desktop app such as Drive's folder sync - don't add it to the CLI, even when a backend endpoint for it exists. Parity with Proton's apps beats API completeness.

The exception is a **local capability over what the user can already fetch**: something that sends no request a command does not already send, changes nothing in the account, and only does more with what has arrived on this machine. Searching the text of Drive files, which no Proton client does, is one - the bytes are the ones `items download` fetches, and what is new is that they are kept and searched here. The rule is about what the CLI asks Proton for, not about what it does with the answer.

## The changelog is the release button

`CHANGELOG.md` is not documentation about releases, it is what causes them. A version section reaching `main` is a release request: CI passes, the Release workflow reads the newest section, and that version's tag, artifacts and release notes all follow from it. Nearly every push adds no section and releases nothing.

- **There is no `[Unreleased]` section here, and adding one is not how to record a change.** The file gains a section only when a release is cut, written then from the commits since the last tag. Between releases it is not touched at all.
- **Never add a version section unless the user asked for a release.** There is nowhere to park an entry: a section is a release.
- **A version section calls for `just test`.** A release ships every command, so the whole live suite is what confirms one, and it is the user's to start. Offer it through the `live-test` skill as part of writing the section, and say the release is unconfirmed until it passes - `just test-fast` cannot answer for a release.
- Write the commit message so the entry can be written from it later: what moved on the surface a user touches, and what that means for them. The commit is where the reasoning is still fresh.
- An entry follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/): the six categories in the specification's order, one line per change, written for the person who types the commands. Internal work gets no entry.
- A release may open with `### Highlights`, above the categories: the few bullets somebody skims to learn what it is about, each `- **Theme** - what they can now do, and where`. Nothing appears there that is not already an entry below, so it is written last, from the ledger. A release whose answer is "bug fixes" has none, and then the section is absent rather than thin.
- `scripts/changelog` parses the file and `just test-fast` fails on a malformed one: a heading that is neither `Highlights` nor one of the six categories, highlights below a category or on `[Unreleased]`, a version that skips a step, a section with nothing in it. `just notes` prints what the release page would say.

## The interface is a language, and it is declared

proton-cli has one grammar, one verb per idea, and one shape per response. All of it is declared in code and checked by `internal/cli/conformance_test.go`, which walks the whole command tree. **Read `internal/cli/kit/lang.go` before adding a command.**

- `proton <app> <collection> <verb> [TARGET…] [--flags]`. A group never acts.
- The program is `kit.Program`, `proton`, and every screen speaks it whichever name was typed. `kit.Alias`, `proton-cli`, is the second name each install channel links beside it; it names the project too, which is why the repo, the module, the packages, the release assets and `~/.config/proton-cli` all keep it. Never write either name as a literal.
- Verbs come from `kit.Verbs`. A word not in there is a word being invented.
- Argument names come from `kit.Placeholders`. `REF` is a full ID, a short ID, or a human handle; Drive uses `PATH` for things that exist in the tree, and a `PATH` also takes the ID a listing printed.
- A record's JSON `id` is the token its commands take, and its ID column prints that same field: an agent pastes `.id` back. `kit.List` and `kit.Show` fail as a bug on a record whose two disagree, so a compound or renamed reference goes under `id` and its halves under names of their own (`event_id`, `item_id`).
- A flag name means exactly one thing CLI-wide. New shared flags go in `kit.Flags`, which the conformance test reads in both directions: an undeclared shared name fails, and so does an entry nothing uses.
- Output goes through `internal/ui`: `kit.List`, `kit.Show`, `kit.Read`, `kit.Mutate`, `kit.Create`. Nothing outside `internal/ui` touches a process stream, and only `internal/app/credentials.go` reads a credential from a human.
- A command's `Short`, `Long`, flag usage and `examples.go` entry are its documentation: they are what `--help` shows and what the generated reference is built from. `internal/cli/help.go` renders every screen, and three of them are golden-tested. A `Long` says what would surprise the person running the command - a constraint, a default, a value list - and never why the design is that way; the reasoning goes in the commit message and, when contributors must keep it, under `CONTRIBUTING.md` › Design rules. **Every user-facing page, `Short`, `Long` and example is written with the `user-docs` skill** (`.agents/skills/user-docs/SKILL.md`): what the reader wants, which page owns which topic, what never goes in.
- Mutations go through `kit.Mutate` or `kit.Create`, which is what makes `--dry-run` structural rather than remembered.
- Anything judgeable from the command line alone must be judged before the network: use `kit.Enum`, `kit.Color`, or cobra's `Args` and `MarkFlagRequired`.
- Selection uses `kit.Select`. Never write a second bulk-filter implementation.
- `internal/ui` has golden tests. Change a response and run `just golden`, then read the diff - it is the review.

## A failure has to leave a trace

Every run records what it did to `~/.config/proton-cli/logs/`, and `proton report` hands that to the maintainer. A user cannot be asked to reproduce a failure with a flag set, so the trace is written whether or not anything went wrong. **When you write code that can fail, decide what a stranger reading the log will need.**

Where to write a line: **anywhere information is about to be destroyed** - a loop carrying on past an error, an `err == nil` that quietly declines a result, a fallback that swallows why it fell back. A loop that discards the error at each `continue` and then reports "none of them worked" leaves nothing to log later; that failure is unfixable no matter what else is instrumented. `internal/cli/conformance_test.go` fails on an `if err != nil { continue }` under `internal/service` or `internal/account` that records nothing.

Which call to use:

| Situation | Use |
| --- | --- |
| Something is missing from the answer | `skip.Record(ctx, kind, ref, reason, err)` |
| Nothing is hidden - the caller refuses, or the gap is visible on screen | `slog.DebugContext`, plus a comment saying *recorded and not counted* and why |
| The run's own envelope: what was invoked, how it ended, a panic | `UI.Trace` |
| Anything during the work | `UI.Log`, or package-level `slog` |

Rules:

- **Declare every attribute name in `redact.Fields`** with a policy. Conformance checks both directions: an undeclared name fails, and so does a declared name nothing writes. Reuse a name before adding one.
- **Log shape, not content.** Counts, a reason from a closed set, an endpoint, a status, a duration, a boolean about the account. Never a subject, filename, search term, secret, or a flag's *value* - those have no name to be written under. An address, ID or path gets a stand-in from `internal/redact`, which is the only thing that decides this and decides it above every destination - the message included, on its way to the file and not to the screen, so a warning may still be a sentence naming the address it is about.
- **A name out of the account reaches an error only through `errs.Naming`.** An address, an ID and a path each have a shape `internal/redact` can find again; what somebody called a vault item or a file is words, and no pattern picks it back out of a finished sentence. `errs.Naming` carries the name beside the error, so its reader is told which of their things failed and `errs.Withheld` records `<name>`. Nothing checks this - never format one in with `%s`.
- **Make the line distinguish causes.** "It failed" earns nothing. Which of the several ways it fails, and the counts around it, is the whole value. A fact that changes the advice is worth one request once the failure has already happened.
- **`skip.Record` counts as well as logs**, so `kit.List` warns that a listing is short and the envelope carries `skipped`. Never hand-roll that: a listing that under-reports and exits `0` is a wrong answer presented as a right one. Kinds and reasons are declared in `internal/skip`; `skip.Hides` marks the kinds whose loss takes their contents too.
- **A request that failed stops the command; only what arrived and will not open is skipped.** A retry fixes the first, while the warning a skip raises calls it a bug or damaged data. `proton.RequestFailed` tells the two apart.
- **`--log-level` is the screen only.** The file is always at debug. Never lower a record's level to keep it off the screen - use `UI.Trace`.
- **Write a warning as a sentence to a person.** At warn and above the screen shows the message alone, under the caution mark, with no attributes beside it - so the message has to stand on its own and carry whatever a reader needs to act, the wait included. Below warn the screen keeps the record form, and the file holds every attribute either way.
- **Phrase user errors with `errs.Problemf`; leave internal failures bare.** `kit.Run` tags an unphrased error out of a command body as exit `7` and invites a report, so a bare `fmt.Errorf` about a mistyped flag reads as "report this", and a polished sentence over a broken key hierarchy hides a real bug.

## Quality Gates

After making code changes, run these in order. Stop on the first failure and fix it before continuing.

**A live run is the user's decision, and the `live-test` skill is how it is put to them.** `just test` takes about a quarter of an hour, spends allowances Proton meters by the hour, and acts on three real accounts - one of them somebody's own. Outside the skill an agent runs **`just test-fast`** and nothing else. When a change wants live confirmation - a new command, anything touching a request, a fix that only the live API can confirm - follow `.agents/skills/live-test/SKILL.md`: it works out which tests the change points at, offers them in a questionnaire beside the full run, and starts nothing until the user picks one.

- **Name the tests, never the suite, when a subset can answer.** The coverage option records what the run reached, so a change that opened a new endpoint leaves it in `tests/api-coverage.golden` and one that reached nothing new leaves the file alone. The questionnaire carries one line per test saying what that test proves about the change, so the user judges the list rather than trusting it. Read `tests/live/` to find them; a test that does not exist yet is a test to write first, not a reason to run everything.
- **Say what the subset cannot prove.** A state no test account is in, a path only reachable by hand - name it, and how the user could see it for themselves.
- **Offer the full run only when a subset cannot answer** - a change under every command (`kit.Run`, the client, the key hierarchy, the harness itself), or a release, where the version section in `CHANGELOG.md` ships all of them. Then say which. "To be safe" is not one of them.

Never start one to find out.

1. **Tests** - `just test-fast` is the gate an agent runs, and it is run as the recipe rather than as the `go test` line behind it: a package pattern wide enough to be convenient is wide enough to include `tests/live`, which signs three real accounts in without asking. It covers unit, golden, conformance, the rules the live suite is held to, and the offline suite. No credentials, about twenty seconds. `just test` adds the live suite, in lanes four at a time, against all three accounts; it reaches a run through the `live-test` skill and the user's pick. A live run fails on the first sign of Proton rate-limiting rather than pressing on, so a failure that says so means wait, not fix the code.
2. **Lint** - **always run `just lint`** and fix everything before considering the work done. It regenerates the command reference and formats every file `dprint.json` covers, then checks the workflows with `actionlint`, the release configuration with `goreleaser check`, the shell scripts with `shellcheck`, and the Go with `golangci-lint` (CGO-free, so no C compiler needed). CI runs the same recipe and then fails on anything it rewrote, so leaving a generated file stale is the same failure as leaving a finding. dprint leaves Markdown tables and code blocks as written, because aligned columns pad every row to the longest cell and a code block holds output exactly as the build prints it. A file a generator writes belongs in the `excludes` of `dprint.json` unless it comes out already formatted, because the formatter and the generator would rewrite each other's output.
3. **Build** - `just build` produces the release-shaped binary.
4. **Packaging, when the release surface moved** - `just snapshot` builds every artifact a tag would, without publishing. Run it after touching `.goreleaser.yaml`, the completions or the embedded helpers.
5. **Coverage, when the CLI's requests moved** - `just test-fast` fails when the CLI can send a request no test has ever sent, which is how an agent finds out. It is recorded by a live run, so it takes the `live-test` skill: **the coverage option over the same subset the change wanted confirmed** adds what it reached to `tests/api-coverage.golden`. The full coverage run rewrites the file, which is what it takes to *remove* a line a subset cannot know is stale. Either way the diff is committed, so it is read together. See [Testing](#testing).

A green CI run on `main` is what starts Release, so after a push to `main` watch that run too.

## Testing

There are **two tiers, and one thing separates them: does answering the question need Proton.** Nothing else - not a subscription, not which account, not how fast it is. `tests/AGENTS.md` is the whole story; the parts that decide what an agent may do:

- **`just test-fast` is always safe** - every package but `tests/live`, no API, no credentials, about twenty seconds, and the only one an agent starts by itself.
- **Never hand `go test` a pattern that can reach `tests/live`.** `./...`, `./tests/...` and `./tests/live/` all start the live suite, and nothing asks first: the nine variables are already in the shell a developer works in, so `TestMain` signs all three accounts in and goes. `just test-fast` exists because the safe set cannot be written as a wildcard - it builds the package list by excluding the live one. Name packages explicitly or use the recipe.
- **A live run killed part-way is worse than one never started.** `t.Cleanup` is skipped, so whatever a test made stays on a real account, and the closing photograph of the paid account never runs. A pipe that closes early is enough to do it: `go test … | head` kills the run on the first SIGPIPE. Anything that reaches Proton goes through the `live-test` skill, which runs it detached and reports a line a minute, and is never piped.
- **`just test` is the user's.** It signs in all three accounts, including a paid one somebody actually uses, and runs the live suite against them. An agent that wants it puts it in the `live-test` questionnaire and says why.
- **All nine `PROTON_CLI_TEST_*` variables are required**, and the suite refuses to start rather than skipping what it cannot reach. `tests/account` is the list.
- **What limits how often it can be run is the sending allowance, not the clock.** The free accounts are capped at fifty messages an hour and a hundred and fifty a day. Two runs back to back are fine; four in an hour will start failing on the quota, and those failures look like bugs but are not. When in doubt, wait rather than debug.
- **The coverage run over a named subset is how a change is confirmed live**, and what to offer by default. One regex covers every test a change touches, and the run records what those tests reached on top of what was recorded before. The test run is the same without touching the recording; the whole suite is for changes under every command and for a release, and nothing else. What to offer after implementing is spelled out under [Quality Gates](#quality-gates).
- **`just coverage` is the only thing that takes a line away.** A subset run cannot tell a stale recording from an endpoint it simply did not visit, so it only ever adds. A full re-record is for a change that *narrowed* what the CLI sends.
- **`just test-report`** says where the time went and how deep each command's request graph was.
- **`just docs`** regenerates the command reference from the tree; `just lint` runs it too, and CI fails on the diff. Inside an app's directory every markdown file except `README.md` is generated, one per collection - never edit one. Change the command's `Short`, `Long`, flag usage or `examples.go` entry.
- **Unit test file naming**: name a unit test file after the source file it tests, with `_test.go` appended (e.g. `size.go` → `size_test.go`) - never after a symbol or after a file that doesn't exist. The live suite is one file per collection, named the way the command is: `mail_messages_test.go`, `pass_vaults_test.go`.

## Reference Source

The Proton WebClients TypeScript source is available at `/tmp/proton-cli-WebClients/` (cloned from https://github.com/ProtonMail/WebClients). Use it as the primary reference for:

- API endpoint signatures, request/response shapes (`packages/shared/lib/api/`)
- Encryption flows and key handling (`packages/shared/lib/keys/`, `packages/crypto/`)
- How the web client calls endpoints (parameter names, types, ordering)
- Constants and enums (`packages/shared/lib/constants.ts`, etc.)

**Drive is the exception**: its app calls `@protontech/drive-sdk`, so the shared package declares little of Drive any more. The SDK is at `/tmp/proton-cli-DriveSDK/` (cloned from https://github.com/ProtonDriveApps/sdk), and `client/js/src/internal/apiService/driveTypes.ts` is Proton's own OpenAPI for Drive: every path, parameter, body and response.

If a clone is missing or stale, run:

```bash
just sources
```
