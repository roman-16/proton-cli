# proton drive sync

Folders kept the same on this computer and in Drive.

Every command under `proton drive sync`, with the arguments and flags it takes. For these commands in use, see [the drive guide](README.md).

Holds `apply`, `create`, `delete`, `get`, `list`, `update` and `watch`.

## `apply`

Sync every folder once, or the ones named.

What changed on either side since the last sync is carried over: new and changed files, moves and renames, and deletions, which go to a trash on the other side. A file changed on both sides is kept twice: this computer's version takes the name of a conflict copy, such as "song (roman-work 2026-12-20).py". Stopping it is safe, and the next run carries on. A folder a running `sync watch` keeps is left to it.

It exits 3 when a folder or its Drive folder is gone, 5 when Proton or the network failed, and 4 when another run had a folder.

```
proton drive sync apply [REF...]
```

```bash
proton drive sync apply
proton drive sync apply ~/studio --dry-run
proton drive sync apply --upload-limit 2MB/s --download-limit 10MB/s --output json
```

## `create`

Sync a folder on this computer with a Drive folder.

Nothing is transferred until `sync apply` runs, or a running `sync watch` takes the new sync up within seconds. A Drive folder that is not there is created. The first sync merges what both folders already hold: the same file on both sides is kept as it is, and different files under one name are both kept.

--exclude takes a pattern the way a .gitignore writes it, and can be given more than once. A folder inside another synced folder is left out of the outer sync.

```
proton drive sync create FOLDER PATH
```

```bash
proton drive sync create ~/studio /Studio
proton drive sync create ~/studio /Studio --exclude '*.tmp' --exclude 'renders/'
```

| Flag | Description |
| --- | --- |
| `--exclude stringArray` | Leave out what this .gitignore pattern matches; repeat for more |

## `delete`

Stop syncing folders.

The files stay as they are, on this computer and in Drive. Syncing the folder again later starts with a full comparison of both sides.

```
proton drive sync delete REF...
```

```bash
proton drive sync delete ~/studio
```

## `get`

Show a sync.

REF is the sync's ID, or its folder on this computer.

```
proton drive sync get REF
```

```bash
proton drive sync get ~/studio
proton drive sync get 4KX2M9QH --output json
```

## `list`

List the folders this computer syncs.

STATE is how the last sync of the folder ended: in sync, failing (it is retried), stopped (the folder or the Drive folder is gone), or not synced yet. DRIVE is where the Drive folder is now; a sync follows its folder wherever it is moved in Drive.

```
proton drive sync list
```

```bash
proton drive sync list
proton drive sync list --output json
```

| Flag | Description |
| --- | --- |
| `--desc` | Reverse the order |
| `--limit int` | How many syncs per page; 0 for all of them |
| `--page int` | Which page of results, counting from zero |
| `--sort string` | Order by: folder, synced (default `folder`) |

## `update`

Change what a sync leaves out.

--exclude replaces the whole list, and can be given more than once. What a new pattern matches stays as it is on both sides and is no longer synced. A running `sync watch` takes the change up within seconds.

```
proton drive sync update REF
```

```bash
proton drive sync update ~/studio --exclude '*.tmp' --exclude 'cache/'
proton drive sync update ~/studio --clear-exclude
```

| Flag | Description |
| --- | --- |
| `--clear-exclude` | Leave nothing out |
| `--exclude stringArray` | Leave out what this .gitignore pattern matches; repeat for more |

## `watch`

Keep every folder in sync until you stop it.

A change on this computer is synced once the folder has been quiet for 5 seconds, and a change in Drive within 30 seconds. One line is printed per change. Syncs created, changed or deleted while it runs are taken up within seconds. Stopping it is safe, and the next start carries on.

Only one watch runs at a time. A failure is retried with growing waits; an ended session stops the watch with exit 2.

```
proton drive sync watch
```

```bash
proton drive sync watch
proton drive sync watch --upload-limit 5MB/s --download-limit 20MB/s --output json
```

---

Every command also takes the [flags that work everywhere](../about/commands.md#flags-that-work-on-every-command).
