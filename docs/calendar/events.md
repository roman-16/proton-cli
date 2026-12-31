# proton calendar events

Events in your calendars.

Every command under `proton calendar events`, with the arguments and flags it takes. For these commands in use, see [the calendar guide](README.md).

Holds `create`, `delete`, `export`, `get`, `import`, `list`, `respond` and `update`.

## `create`

Create an event.

--start takes a day and a time, as 2026-04-16T14:00. A bare day is an event with no time of day, which --all-day has to say as well.

Without --end or --duration an event lasts as long as the calendar it is made in says a new event lasts, which `settings calendars get` shows; an all-day event lasts a day.

--meet gives the event a Proton Meet link, printed below the confirmation. An event with an --attendee gets one anyway while `settings set auto-add-meet-links` is on, and --no-meet leaves it out.

--color gives an event a color of its own; without one it is drawn in its calendar's. Once it has one there is no way back. A color of its own is a paid feature: on a free account it is stored but not drawn.

```
proton calendar events create
```

```bash
proton calendar events create --title Dentist --start 2026-04-16T14:00 --duration 1h
proton calendar events create --title Standup --start 2026-04-16T09:00 --duration 15m --rrule 'FREQ=WEEKLY;COUNT=10' --remind 15m
proton calendar events create --title Holiday --start 2026-07-01 --all-day --calendar Personal
proton calendar events create --title 'Design review' --start 2026-04-20T10:00 --end 2026-04-20T10:45 --attendee jane@example.com --location 'Room 3'
proton calendar events create --title Renewal --start 2026-09-01T09:00 --remind 1d:email
proton calendar events create --title Deadline --start 2026-04-30T17:00 --duration 1h --color strawberry
proton calendar events create --title 'Design review' --start 2026-11-03T10:00 --duration 30m --meet
proton calendar events create --title 'Coffee' --start 2026-11-03T15:00 --attendee jane@example.com --no-meet
```

| Flag | Description |
| --- | --- |
| `--all-day` | An event with no time of day |
| `--attendee stringArray` | Invite someone, as EMAIL or EMAIL:optional; Proton users are added directly, others are emailed (repeatable) |
| `--calendar string` | Which calendar, by name or ID (default: your default calendar) |
| `--color string` | Set the color, by name (purple) or hex (#8080FF) |
| `--description string` | Set the description |
| `--duration string` | Set how long it lasts (e.g. 15m, 1h, 2h30m, 3d) |
| `--end string` | Set the end: the last day it runs through, or a day and a time |
| `--location string` | Set where it is |
| `--meet` | Give it a Proton Meet link |
| `--no-meet` | Leave out the Proton Meet link your settings would add |
| `--remind stringArray` | Remind this long before the start, as DURATION or DURATION:email (repeatable) |
| `--rrule string` | Set the recurrence rule, e.g. FREQ=WEEKLY;COUNT=10 |
| `--start string` | Set the start: a day, or a day and a time (2026-04-16, 2026-04-16T14:00, or full RFC 3339) |
| `--status string` | Set whether it is going ahead: confirmed, cancelled |
| `--title string` | Set the title |

## `delete`

Delete events.

A reference that names one occurrence of a recurring event deletes only that occurrence. Add --onwards to delete it and every later one, or drop the @ part of the reference to delete the whole series. A series with guests takes no --onwards: `events update --rrule` ends it earlier.

Guests outside Proton are emailed a cancellation first. When it cannot be sent, the event stays.

```
proton calendar events delete REF...
```

```bash
proton calendar events delete Dentist
proton calendar events delete 4f2a1b9c@2026-05-04T09:00 --onwards
```

| Flag | Description |
| --- | --- |
| `--onwards` | Also delete every later occurrence of the series |

## `export`

Write events out as an .ics file.

With neither --after nor --before it covers the next 30 days, starting today. With one of them, it covers the 30 days starting or ending there. --all covers every event, whenever it is.

A recurring series is written once, with its rule, so another client reads it back as the same series.

```
proton calendar events export
```

```bash
proton calendar events export --after 2026-01-01 --before 2026-12-31 --dest year.ics
proton calendar events export --calendar Work --dest - > work.ics
proton calendar events export --calendar Work --all --dest-dir .
```

| Flag | Description |
| --- | --- |
| `--after string` | First day to include (YYYY-MM-DD) |
| `--all` | Act on everything in scope, rather than a subset |
| `--before string` | Last day to include (YYYY-MM-DD) |
| `--calendar string` | Which calendar, by name or ID (default: all of them) |
| `--dest string` | Write to this path, or - for stdout |
| `--dest-dir string` | Write into this directory, keeping each item's own name |
| `--force` | Overwrite a file that already exists |

## `get`

Show one event, decrypted.

Each attendee is listed with their answer: accepted, tentative, declined or pending. Somebody outside Proton answers by email, and the answer shows once that email is opened in Proton Mail or with `mail messages get`.

```
proton calendar events get REF
```

```bash
proton calendar events get Dentist
proton calendar events get 4f2a1b9c@2026-04-22T09:00
```

## `import`

Read events in from an .ics file, or from stdin with -.

An event is addressed by its UID, so reading a file back changes that event rather than making a second one.

Participants are left out. An imported event is a record; no invitations are sent.

A color in the file becomes the nearest of Proton's twenty accent colors, since those are the only ones it stores.

```
proton calendar events import PATH
```

```bash
proton calendar events import holidays.ics
proton calendar events import --calendar Work team.ics
curl -s https://example.com/team.ics | proton calendar events import -
```

| Flag | Description |
| --- | --- |
| `--calendar string` | Which calendar to import into, by name or ID (default: your default calendar) |

## `list`

List what is on your calendars between two dates.

With neither --after nor --before it covers the next 30 days, starting today. With one of them, it covers the 30 days starting or ending there.

--keyword matches the title, the location, the description, the organizer and the people invited. On its own it covers every event there has been and the next three years of every repeating one; with --after or --before it covers those days instead.

Each occurrence of a recurring event is listed on its own day, with a reference that names that occurrence.

Covers every calendar unless --calendar narrows it to one.

```
proton calendar events list
```

```bash
proton calendar events list
proton calendar events list --after 2026-04-15 --before 2026-04-30
proton calendar events list --calendar Work
proton calendar events list --keyword dentist
```

| Flag | Description |
| --- | --- |
| `--after string` | First day to include (YYYY-MM-DD) |
| `--before string` | Last day to include (YYYY-MM-DD) |
| `--calendar string` | Which calendar, by name or ID (default: all of them) |
| `--keyword string` | Match text in the title, location, description, organizer or attendees |
| `--limit int` | How many events per page; 0 for all of them |
| `--page int` | Which page of results, counting from zero |

## `respond`

Answer an invitation, telling the organizer.

```
proton calendar events respond REF
```

```bash
proton calendar events respond 'Team sync' --answer accept
proton calendar events respond 'Team sync' --answer decline
```

| Flag | Description |
| --- | --- |
| `--answer string` | Your reply to the invitation: accept, tentative, decline |

## `update`

Change an event.

Anything you do not mention is left alone, including the reminders and the recurrence.

--start takes a day, which moves the event and leaves its time of day alone, or a day and a time, which gives an all-day event a time of day and makes it last what the calendar says a new event lasts. --all-day takes the time of day away again; --all-day=false is the other direction and needs a --start saying which time.

A reference that names one occurrence of a recurring event changes only that occurrence. Add --onwards to change it and every later one, or drop the @ part of the reference to change the whole series, which --dry-run will show you before you do. With --onwards, the new series' reference is printed. A series with guests takes no --onwards.

Guests outside Proton are emailed about a change to anything but the color and the reminders.

A change to a whole series also reaches the occurrences changed on their own, except where one has a value of its own.

Moving a whole series, or giving it another pattern with --rrule, drops the changes made to single occurrences, and --onwards drops those from that occurrence on. Either asks first, or takes --yes. A rule that only ends the series earlier or later keeps them. Cancelled occurrences stay cancelled across --onwards. --rrule changes a series, so it needs the whole series or --onwards.

--meet gives the event a Proton Meet link, printed below the confirmation. --no-meet takes it off and deletes its meeting, except on one occurrence or with --onwards, where the series keeps the meeting.

--color gives an event a color of its own; without one it is drawn in its calendar's. Once it has one there is no way back. A color of its own is a paid feature: on a free account it is stored but not drawn.

```
proton calendar events update REF
```

```bash
proton calendar events update Dentist --start 2026-04-16T15:30
proton calendar events update 4f2a1b9c@2026-04-22T09:00 --location 'Room 3'
proton calendar events update 4f2a1b9c@2026-04-22T09:00 --title Standup --onwards
proton calendar events update Offsite --all-day
proton calendar events update Offsite --all-day=false --start 2026-07-01T09:00 --end 2026-07-01T17:00
proton calendar events update Dentist --color pacific
proton calendar events update 'Design review' --meet
proton calendar events update 'Design review' --no-meet
```

| Flag | Description |
| --- | --- |
| `--all-day` | Turn it into an event with no time of day |
| `--color string` | Replace the color, by name (purple) or hex (#8080FF) |
| `--description string` | Replace the description |
| `--duration string` | Replace how long it lasts (e.g. 15m, 1h, 2h30m, 3d) |
| `--end string` | Replace the end: the last day it runs through, or a day and a time |
| `--location string` | Replace where it is |
| `--meet` | Give it a Proton Meet link |
| `--no-meet` | Take its Proton Meet link off |
| `--no-remind` | Remove the reminders |
| `--onwards` | Also change every later occurrence of the series |
| `--remind stringArray` | Remind this long before the start, as DURATION or DURATION:email (repeatable) |
| `--rrule string` | Replace the recurrence rule, e.g. FREQ=WEEKLY;COUNT=10 |
| `--start string` | Replace the start: a day, or a day and a time (2026-04-16, 2026-04-16T14:00, or full RFC 3339) |
| `--status string` | Replace whether it is going ahead: confirmed, cancelled |
| `--title string` | Replace the title |

---

Every command also takes the [flags that work everywhere](../about/commands.md#flags-that-work-on-every-command).
