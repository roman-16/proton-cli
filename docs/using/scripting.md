# Scripting

Data goes to stdout, everything else to stderr, and exit codes say what went wrong. So proton composes with the rest of your shell instead of fighting it.

See [Output and exit codes](output.md) for the response shapes in full.

## Capture a new ID

Commands that create something print the new ID to stdout, so a plain assignment works:

```bash
LABEL=$(proton mail settings labels create --name Work --color purple)
VAULT=$(proton pass vaults create --name Automation)
MSG=$(proton mail messages send --to me@proton.me --subject Deploy --body "Done.")
```

## Read JSON with `jq`

```bash
# every unread subject
proton mail messages list --unread --output json | jq -r '.messages[].subject'

# senders of everything older than a week, deduplicated
proton mail messages list --before 2026-04-08 --folder all --limit 0 --output json | jq -r '.messages[].from_address' | sort -u

# total size of a Drive folder
proton drive items list /Backup --output json | jq '[.items[].size] | add'

# every vault name
proton pass vaults list --output json | jq -r '.vaults[].name'

# today's agenda, one line per event
day=$(date +%F)
proton calendar events list --after "$day" --before "$day" --output json |
  jq -r '.events[] | if .all_day then "all day  \(.title)" else "\(.start[11:16])    \(.title)" end'
```

Every list is an object keyed by its plural name, always with a `count`:

```bash
proton mail messages list --output json | jq '.count'
proton drive items list /Backup --output json | jq -r '.items[].name'
```

Keys are `snake_case`, IDs are always complete, and enumerated values are names rather than numbers: `"type": "file"`, not `"type": 2`. A record's `id` is what you pass to the next command:

```bash
proton calendar events list --keyword Dentist --output json | jq -r '.events[0].id' | xargs proton calendar events get
```

## Use exit codes as control flow

```bash
if proton pass items get "deploy-key" >/dev/null 2>&1; then
  echo "secret exists"
fi

proton contacts get jane
case $? in
  0) echo "found" ;;
  3) echo "no such contact" ;;
  4) echo "ambiguous, be more specific" ;;
esac
```

A mutation also reports itself structurally, which is easier to check than parsing a sentence:

```bash
proton mail messages trash --older-than 1y --output json | jq '.count'
```

## Stream instead of writing temporary files

A single `-` means stdin for an input and stdout for an output:

```bash
# back up a database straight into Drive
pg_dump mydb | gzip | proton drive items upload - /Backups/db.sql.gz

# restore it without landing on disk
proton drive items download /Backups/db.sql.gz --dest - | gunzip | psql mydb

# mail a report generated on the fly
generate-report | proton mail messages send --to team@example.com --subject "Nightly report" --body -

# encrypt something with your own tooling on the way out
proton drive items download /report.pdf --dest - | gpg --encrypt --recipient me > report.pdf.gpg
```

## Archive mail to disk

`export` writes ordinary RFC 822 `.eml` files.

```bash
# a year of archive, one .eml per message, named "<date> <subject>.eml"
proton mail messages export --folder archive --older-than 1y --all --dest-dir ./mail-backup

# a whole folder as a single mbox, ready for Thunderbird or mutt
proton mail messages export --folder inbox --all --format mbox --dest inbox.mbox

# one message straight into another tool
proton mail messages export "Invoice #2291" --dest - | formail -X ""

# metadata and bodies only, skipping attachment downloads - much faster
proton mail messages export --folder all --all --no-attachments --dest-dir ./index
```

Exported files are not encrypted, so put them somewhere you would be comfortable putting the mail itself.

To go the other way, read a file back into a draft or a send:

```bash
proton mail drafts create --eml ./message.eml
proton mail messages send --eml ./message.eml --to someone-else@proton.me
```

## Answer mail from a script

```bash
# acknowledge everything unread from a sender, then archive it
proton mail messages list --from alerts@example.com --unread --folder all --output json | jq -r '.messages[].id' | while read -r id; do
      proton mail messages reply "$id" --body "Received, thanks." --no-signature
      proton mail messages move "$id" --into archive
    done
```

## Recipes

### Desktop notifications

`mail messages watch` and `calendar reminders watch` stay attached and print a line the moment something happens, so whatever shows notifications on your machine can read from them.

```bash
# Linux
proton mail messages watch --output json |
  jq --unbuffered -r '[.from_name, .subject] | @tsv' |
  while IFS=$'\t' read -r from subject; do notify-send "$from" "$subject"; done

# macOS
proton mail messages watch --output json |
  jq --unbuffered -r '[.from_name, .subject] | @tsv' |
  while IFS=$'\t' read -r from subject; do
    osascript -e "display notification \"$subject\" with title \"$from\""
  done

# Windows (PowerShell, with the BurntToast module)
proton mail messages watch --output json | jq --unbuffered -c . | ForEach-Object {
  New-BurntToastNotification -Text $_.from_name, $_.subject
}
```

Calendar reminders carry a ready-made sentence in `says`, so theirs is shorter:

```bash
proton calendar reminders watch --output json |
  jq --unbuffered -r .says |
  while read -r line; do notify-send "Reminder" "$line"; done
```

A watcher reports what happens while it is watching. It never replays what arrived before it started.

### Unread count in a status bar

```bash
proton mail conversations count --folder inbox --output json | jq '.folders_or_labels[0].unread'
```

Waybar, polybar, i3blocks and tmux can each run that on an interval. A minute apart is plenty; see [Rate limits](#before-you-automate) before polling faster.

### Run a watch under systemd

```ini
# ~/.config/systemd/user/proton-mail-watch.service
[Unit]
Description=Proton Mail arrivals

[Service]
Environment=PROTON_NO_INPUT=1
ExecStart=/bin/sh -c 'proton mail messages watch --quiet --output json \
  | jq --unbuffered -r "[.from_name, .subject] | @tsv" \
  | while IFS=$(printf "\t") read -r f s; do notify-send "$f" "$s"; done'
Restart=always

[Install]
WantedBy=default.target
```

```ini
# ~/.config/systemd/user/proton-reminders-watch.service
[Unit]
Description=Proton Calendar reminders

[Service]
Environment=PROTON_NO_INPUT=1
ExecStart=/bin/sh -c 'proton calendar reminders watch --quiet --output json \
  | jq --unbuffered -r .says \
  | while read -r line; do notify-send Reminder "$line"; done'
Restart=always

[Install]
WantedBy=default.target
```

`systemctl --user enable --now proton-mail-watch proton-reminders-watch` starts both. A watch stops cleanly on SIGTERM, so `systemctl --user stop` is not logged as a failure.

The same unit shape keeps a [local index](../index/README.md) current, so a search answers without catching up first. While a watch runs, a search reads the copy as of its last poll, at most 30 seconds old:

```ini
# ~/.config/systemd/user/proton-index-watch.service
[Unit]
Description=Proton local index

[Service]
Environment=PROTON_NO_INPUT=1
ExecStart=/usr/local/bin/proton index watch --quiet
Restart=always

[Install]
WantedBy=default.target
```

With a timer instead of a daemon, run `proton index update` on a schedule. A search then catches the index up itself, so it answers from the account as of the command.

Which folders count as an arrival is a setting of its own. `mail settings folders list` shows it per folder under NOTIFY, and `folders create` and `folders update` take `--notify`. Without `--folder`, the watch covers the inbox plus every folder marked that way.

### Keep folders in sync under systemd

`proton drive sync watch` keeps every folder `proton drive sync create` set up, and stops cleanly on SIGTERM. Each change is one JSON line, so a notifier can pick out conflicts and stops:

```ini
# ~/.config/systemd/user/proton-sync.service
[Unit]
Description=Proton Drive sync

[Service]
Environment=PROTON_NO_INPUT=1
ExecStart=/bin/sh -c 'proton drive sync watch --quiet --output json \
  --upload-limit 5MB/s --download-limit 20MB/s \
  | jq --unbuffered -r "select(.event == \"conflict\" or .event == \"stopped\") | [.folder, .event, .path // .reason] | @tsv" \
  | while IFS=$(printf "\t") read -r folder event what; do notify-send "$event: $folder" "$what"; done'
Restart=always

[Install]
WantedBy=default.target
```

With a [policy that asks about mutations](confirmations.md#writing-a-policy), add `--yes`.

On a server, sync on a timer instead. `proton drive sync apply` syncs every folder once, and its exit code says whether a folder is gone or the next run should try again: [sync apply](../drive/sync.md#apply).

```ini
# /etc/systemd/system/proton-sync.service
[Service]
Type=oneshot
Environment=HOME=/var/lib/proton PROTON_NO_INPUT=1
ExecStart=/usr/local/bin/proton drive sync apply --quiet --output json
```

### Nightly backup with cron

```cron
0 3 * * * /usr/local/bin/proton-backup >/dev/null
```

```bash
#!/usr/bin/env bash
# /usr/local/bin/proton-backup
set -euo pipefail

# Signing in again as the same account does nothing, so running this every time
# costs nothing and recovers on its own from a session that expired.
proton account login --user me@proton.me --password-file ~/.proton-pw
proton drive items upload --recursive /var/backups /Backups
```

### Keep the inbox tidy

```bash
#!/usr/bin/env bash
set -euo pipefail

# archive read newsletters older than a week
proton mail messages move --into archive --from newsletter@example.com --older-than 7d

# bin anything left in spam after a month
proton mail messages delete --folder spam --older-than 30d --yes
```

Run it once with `--dry-run` appended to each command before trusting it.

The `--yes` is not optional. A cron job has no terminal, so anything that removes permanently, or removes what a filter picked out, refuses rather than waiting for an answer nobody can give. See [Dry runs and confirmations](confirmations.md#in-a-script).

### Fence off what a job may do

When the thing running proton is a scheduler or an agent rather than you, say what it may not do and let a mistake fail loudly:

```bash
export PROTON_CONFIRM='deletions=deny, drive:all=deny'
```

A permanent deletion then exits `6` and touches nothing, and `--yes` does not get past it. So the `--yes` your job needs for the trashing it *is* meant to do cannot quietly authorise more.

To keep a policy from following you around, point the job at its own file:

```bash
PROTON_CONFIG=/etc/proton/backup.yaml proton drive items upload ~/Documents /Backups
```

The full syntax is in [Writing a policy](confirmations.md#writing-a-policy). When the thing running proton is an agent, [AI agents](agents.md) covers what it can be taught and what to fence off.

### Systemd timer

```ini
# ~/.config/systemd/user/proton-backup.service
[Service]
Type=oneshot
Environment=PROTON_NO_INPUT=1
LoadCredential=proton:%h/.proton-pw
ExecStart=/usr/bin/proton account login --user me@proton.me --password-file %d/proton
ExecStart=/usr/bin/proton drive items upload --recursive %h/Documents /Backups
```

```ini
# ~/.config/systemd/user/proton-backup.timer
[Timer]
OnCalendar=daily
Persistent=true

[Install]
WantedBy=timers.target
```

### Out of office

```bash
proton mail settings autoreply set --repeat fixed --start "$(date -d 'next monday 09:00' +%Y-%m-%dT%H:%M)" --end "$(date -d 'next friday 18:00' +%Y-%m-%dT%H:%M)" --body "Away this week. For anything urgent, contact team@example.com."

# and when you are back
proton mail settings autoreply disable
```

### An alias per signup

```bash
alias() {
  proton pass aliases create --prefix "$1" --mailbox me@proton.me
}
alias newsletter-xyz
```

## Before you automate

- **Credentials.** Hand the password to `account login` with `--password-file`, from a path only your user can read; systemd's `LoadCredential=`, Kubernetes secrets and Docker secrets all give you one. A [two-password](../account/README.md#two-password-mode) account adds `--second-password-file`, a Pass [extra password](../pass/README.md#an-extra-password) adds `--extra-password-file`. See [Sign in without a terminal](../account/README.md#sign-in-without-a-terminal).
- **Two-factor.** A code or a security key is only asked for at a fresh login. Sign in once at a terminal so the session file exists, then let the job reuse it.
- **Commands that ask for the password again.** A few do, even with a session; they take `--password-file` and `--password-file -` of their own. [The list](../account/README.md#commands-that-ask-for-the-password-again).
- **Secrets you store.** `pass items create` and `pass items update` take them from `--secret-file NAME=FILE` or `--secret-file NAME=-`, never from a flag value. See [Secrets](../pass/README.md#secrets).
- **CAPTCHAs.** A job that is asked for one exits `2` with the page and a token; solve the page, then run the command again with `--verified TOKEN`. See [Solving a CAPTCHA in a script](../help/troubleshooting.md#solving-a-captcha-in-a-script).
- **Quiet output.** `--quiet` silences the `✓` lines and progress bars, which is what cron wants.
- **Failures.** Exit `5` means come back later, `2` means fix the credential, `9` means check whether the change happened before running it again, and retrying never helps with `6` or `8`. See [Exit codes](output.md#exit-codes).
- **Rate limits.** A loop that acts on many things should sleep between iterations. See [Everything started failing at once](../help/troubleshooting.md#everything-started-failing-at-once).
- **Search lag.** A change reaches `list` a few seconds late. Act on the ID the command printed rather than searching for it again.
