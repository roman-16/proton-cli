# Dry runs and confirmations

Every command that changes something can show you what it would do first. Some commands stop and ask before they act. You can make more of them ask, or refuse outright.

## Preview a change with `--dry-run`

`--dry-run` works on every command that changes state. It resolves references, applies filters, and shows you the rows themselves:

```console
$ proton mail messages trash --from newsletter@example.com --older-than 90d --dry-run
Dry run - would move 3 messages to trash:

ID        FROM          SUBJECT              DATE
────────  ────────────  ───────────────────  ────────────────
hR8sT2vW  Example News  January round-up     2026-01-08 06:00
kM4nP9qL  Example News  December round-up    2025-12-08 06:00
zC7bX1yE  Example News  November round-up    2025-11-08 06:00
```

Dry-run output goes to stderr, so it still appears if you redirect stdout.

## Which commands ask before they act

proton asks in two cases: before it removes something it cannot put back, and before it removes things you did not name yourself. Nothing else stops to ask.

| | You named it | A filter found it |
| --- | --- | --- |
| `delete` · `empty` · `leave` · `uninstall` | asks | asks |
| `trash` | acts | asks |
| everything else | acts | acts |

`calendar events update` also asks when it would drop changes made to single occurrences of a series.

The question shows the things themselves, never just a count:

```console
$ proton mail messages delete --from newsletter@example.com --older-than 90d
Would delete 3 messages:

ID        FROM          SUBJECT              DATE
────────  ────────────  ───────────────────  ────────────────
hR8sT2vW  Example News  January round-up     2026-01-08 06:00
kM4nP9qL  Example News  December round-up    2025-12-08 06:00
zC7bX1yE  Example News  November round-up    2025-11-08 06:00

This cannot be undone. Continue? [y/N]
```

Anything but a plain `y` means no, including pressing Enter.

## In a script

A script has nobody to ask, so the question becomes an error and nothing is removed. `--yes` answers it in advance.

```console
$ proton mail messages delete --folder spam --older-than 30d
Error: Would delete 112 messages. This cannot be undone.
Try:   --yes to confirm, or --dry-run to see what it would touch.
```

## Turn things off

Under `deny` in [the config file](settings.md#the-config-file), name an app, a collection or one command:

```yaml
confirm:
  deny:
    drive: all                # Drive, completely
    calendar: mutations       # Calendar stays readable
    mail messages delete: all # this one command
```

To turn everything off except one app, deny `*` and give that app `default`:

```yaml
confirm:
  deny:
    "*": all
    mail: default
```

Signing in is off as well then, so run `proton account login` first. `proton api` reaches every app, and `api: all` turns it off.

A command that is off exits `6`, and `--yes` does not get past it. What each word covers is under [Writing a policy](#writing-a-policy).

**What is off for a command is off for what other commands do there:**

| Turned off | What happens |
| --- | --- |
| Changing events | `mail messages get` and `mail conversations get` show a guest's answer without recording it on your event |
| Sending mail | An event with a guest outside Proton is refused, as is deleting it, a change you would have to tell them about, and answering an invitation from outside Proton |
| Making, renaming or deleting meetings | `--meet` is refused. An event your settings would give a link is made without one, a renamed event keeps its meeting's title, and `--no-meet` on a whole event is refused |
| Reading an app | `account export` and `index` leave that app out and say so, or refuse when you named it |

```console
$ proton calendar events create --title "Design review" --start 2026-11-03T10:00 --attendee jane@example.com
Error: Inviting jane@example.com means sending mail, and running proton mail messages send is turned off by your confirmation policy.
```

Sending mail looks up the recipient's trusted key even with `contacts` off.

## Making more commands ask

The table above is the floor. It holds with no configuration at all. On top of it you can ask proton to stop for more, or to refuse outright. This is useful when something other than you is typing the commands.

### Writing a policy

In [the config file](settings.md#the-config-file):

```yaml
confirm:
  ask:
    "*": mutations
    pass: all
  deny:
    "*": deletions
    drive: all
    mail drafts send: all
```

Or on one line, for a shell or a CI job:

```bash
export PROTON_CONFIRM='mutations, pass:all, deletions=deny, drive:all=deny, mail drafts send:all=deny'
```

A directive is `[scope:]class[=deny]`.

### The scope

A scope is the start of a command, written as you would type it but without `proton`. Stop wherever you like: at an app, at a collection, or at one whole command.

| Scope | What it covers |
| --- | --- |
| `*` | Every command |
| `mail` | Everything under `proton mail` |
| `mail drafts` | Every verb on drafts: `list`, `create`, `update`, `delete`, `send` |
| `mail drafts send` | That one command and nothing else |

In the file, the scope is the key, so a multi-word scope keeps its spaces: `mail drafts send: all`. On one line it comes before the colon: `mail drafts send:all`.

A scope that names no command is refused when the file loads:

```console
$ proton --confirm 'mail lettuce:all' mail messages list
Error: "mail lettuce" is not a command, so it cannot be a confirmation scope.
Try:   mail
```

### The class

| Class | Commands it covers |
| --- | --- |
| `reads` | Anything that does not change state |
| `mutations` | Anything that does |
| `deletions` | `delete`, `empty`, `uninstall`, `api` |
| `all` | Every command |
| `default` | Nothing beyond the table above, so a narrower scope can opt out of a broader directive |

`proton api` sends whatever request you type, so it counts as a deletion whichever method you give it. A policy covering `deletions` or `mutations` covers every raw request, `GET` included.

`proton drive sync watch` counts as a mutation, and it is asked about once, before it starts.

### Exceptions

The narrowest scope that mentions a command decides, so a broad rule can take exceptions:

```bash
# every change asks, except in Drive, where the usual rules apply
PROTON_CONFIRM='mutations, drive:default'

# reading anything asks, except the one listing a script runs constantly
PROTON_CONFIRM='reads, mail messages list:default'
```

An exception to a `deny` is written as a `deny` of its own, since `default` only takes a command out of an `ask`:

```bash
# nothing in the index may be changed, except listing what is there
PROTON_CONFIRM='index:all=deny, index list:default=deny'
```

That holds **within** one place a policy is written. Between the file, the variable and the flag it does not: each is weighed on its own and the strictest wins. An exception written in one of them cannot stand down a rule written in another.

## Ask

```console
$ proton mail drafts send 7fK2mQ
Would send 1 message. Continue? [y/N]
```

A command that changes nothing has no filter to resolve and nothing to count, so it names itself:

```console
$ proton pass items list
Would run proton pass items list. Continue? [y/N]
```

In a script the question becomes an error, and `--yes` answers it in advance.

## Deny

```console
$ proton mail messages delete 5bH2xR9t --yes
Error: Deleting is turned off by your confirmation policy.
```

The exit code is `6`. Nothing answers a deny: not `--yes`, not `--dry-run`, and not a `--confirm` on the command line. To lift it, edit the file that declared it.

**A deny is not a security boundary.** It stops a command run carelessly. Anything running as you can edit the config file that declares it.
