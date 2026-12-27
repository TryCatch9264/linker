# Design: a Windows install for all users

Status: proposal, for review before building.

Linker for Windows installs itself for one person: `Linker.exe` copies itself
to `%LOCALAPPDATA%\Programs\Linker` on first start (`internal/wininstall`),
with a Start menu shortcut and an "Apps & features" entry under HKCU, and
updates replace that copy without administrator rights. This stays the
default. Shared computers (a family PC, a lab, a small office) want one copy
in `C:\Program Files\Linker` that every account can start, as other
programs do.

## Choosing it

- **Settings › General › "Install for everyone on this computer"**, with
  the Windows shield: it asks for administrator rights (UAC), installs, then
  restarts Linker from the new place. It is shown only on Windows, and only
  while Linker runs from a per-user install.
- **`Linker.exe --install-all-users`**, for administrators and deployment
  tools (Intune, Group Policy scripts). Run from an elevated prompt it asks
  nothing; otherwise it asks for elevation once. `--dry-run` prints what it
  would do. It sits beside the existing `--install-helper` and
  `--uninstall`.
- **First start is unchanged**: a downloaded `Linker.exe` still installs
  for the person running it, without a question. Asking everyone on first
  start would slow down the common case for the few who share a computer.
- **No `linker` CLI command for now.** The `linker app ...` commands are
  about apps that use the network (`app list`, `app route`), so
  `linker app install` would read as "route an app". The CLI is a separate
  program that cannot install the app it does not contain; it can point to
  `Linker.exe --install-all-users` in its help.

## Where things go

| What | Per user (today, unchanged) | All users |
|---|---|---|
| Program | `%LOCALAPPDATA%\Programs\Linker\Linker.exe` | `C:\Program Files\Linker\Linker.exe` |
| Install record, kept previous version | `%APPDATA%\linker\updates` | `%ProgramData%\Linker\App` (administrators write, users read) |
| Start menu | the person's Start menu | the common Start menu (`%ProgramData%\...\Start Menu\Programs`) |
| "Apps & features" entry | HKCU | HKLM |
| Settings, profile, subscriptions, secrets, logs | `%APPDATA%\linker` | the same: each person keeps their own |
| Login item | HKCU Run | HKCU Run: each person turns it on or off for themselves |
| `linker` CLI | `~\.local\bin\linker.exe` | the same, per person |

The Linker Helper (enhanced mode) already installs its service program in
`C:\Program Files\Linker`. The app goes in the same folder and creates it
with the Helper's permissions (SYSTEM and Administrators full control,
Users read and run), so it does not matter which is installed first. Each
removes only its own files, and the folder goes when it is empty.

Nothing per person is written to Program Files or ProgramData: a second
account that starts Linker gets its own `%APPDATA%\linker` as today.

Autostart stays per person rather than HKLM Run. HKLM Run would start
Linker, with a tray icon, for every account, including people who never
use it.

## Elevation

The non-elevated app starts the elevated part with `ShellExecuteEx`
("runas") and the person's SID. It waits for a ready file, as updates do
today (#242). A dismissed UAC prompt changes nothing: the existing
`elevation.ErrCancelled` reports it.

The elevated part only does machine-wide work:
- copies the program in;
- writes the HKLM entry, the common shortcut and `%ProgramData%\Linker\App\install.json`.

The person's own part runs back in their normal process: their login item
and their old per-user copy. A standard user needs an administrator's
password at the prompt, as for any program install.

## Updates: a UAC prompt once per update

**Choice: the all-users program is replaced by an elevated step that asks
once per update. There is no scheduled task or service.**

1. Each person's Linker finds and downloads the update into their own
   `%APPDATA%\linker\updates`, and checks it against `SHA256SUMS`, as today.
2. "Install update" shows the shield. Linker starts the **installed**
   `C:\Program Files\Linker\Linker.exe` elevated with
   `--apply-update <file> --version <v>`. That program is trusted, because
   only administrators can write its folder. The downloaded file is not
   elevated, so it never runs with administrator rights.
3. The elevated step copies the file into `%ProgramData%\Linker\App\staging`.
   It fetches `SHA256SUMS` for that version itself over HTTPS and checks the
   copy. A program running as the person cannot swap the file between the
   check and the install, because the copy is the file that was checked.
4. It waits for the person's Linker to quit, swaps the program (`swapExe`,
   which puts the old one back on failure) and keeps the previous copy (see
   below). Then it starts the new Linker for the person again, not
   elevated.

Other people signed in at the same time keep running the old copy: Windows
lets a running program be renamed. Their Linker sees that the installed
version is newer than the one running and says "Restart Linker to use
version X". It does not download the update again.

A standard user who cannot approve the prompt sees "An administrator needs
to approve this update". Automatic checks and downloads go on. Installing
never happens silently.

Why not a scheduled task or service running as SYSTEM:
- **Security:** it would let any account have a SYSTEM process replace a
  program in Program Files. Windows builds are not code-signed, so the
  SYSTEM side would trust a file because a standard user handed it over
  plus a checksum from the same release. A bug there would become a local
  privilege escalation.
- **Control:** administrators of shared computers usually want to approve
  what gets installed.
- **More parts:** registering the task, updating the task itself,
  removing it.

We can revisit this once Windows builds are code-signed. Then the Helper
service, already LocalSystem when installed, could check the signature
and apply updates without a prompt.

## Going back to the previous version (#510, #521)

- **Where the copy goes:** the copy kept before an update goes to
  `%ProgramData%\Linker\App\previous.noindex\Linker.exe`, with
  `previous.json` beside it. The elevated step writes both, so every
  account's Linker can read them and show the Settings row.
  `previous.json` records the copy's SHA-256, as today.
- **Going back:** this needs elevation, like an update. It uses the same
  `--apply-update` path with the kept copy as the source, checked against
  the SHA-256 in `previous.json`. That file is reliable because only
  administrators can write it.
- **The profile check stays per person:**
  - The person who installed the update has a backup from before it, and
    is asked about their profile as today.
  - Other people have no such backup, so their profile is kept. Profile
    keys an older version does not know are kept since #509.
- **Channels stay a per-person setting:**
  - Whoever approves an update installs the version their channel offers.
  - A person on the stable channel is never offered an older version than
    the one installed, only going back.
  - Dismissing an update is per person.

## Uninstalling

"Apps & features" runs `Linker.exe --uninstall --all-users`, which asks for
elevation.

- **Removed:**
  - the program and the CLI copy in `C:\Program Files\Linker`, but not
    the Helper's files;
  - the common shortcut and the HKLM entry;
  - `%ProgramData%\Linker\App`;
  - the login item of the person uninstalling.
- **Kept:** everyone's data folder, as today.
- **Other signed-in people:** if they still run Linker, the uninstall
  stops and names them, and asks for Linker to be quit first. A clean quit
  turns off that person's system proxy. A Linker that is simply ended
  would leave their proxy pointing at a closed port.
- **Other accounts' login items and CLI copies:** they stay. Windows skips
  a login item whose program is gone, and the CLI copy works on its own.

## Moving from a per-user install

- **The person who installs for all users:**
  - Once the elevated step succeeds, their own Linker removes its per-user
    copy, its HKCU entry and its Start menu shortcut.
  - It points their login item at the new program and starts it.
  - Their data folder stays where it is.
- **Other accounts with their own per-user install:**
  - The next time they start Linker, the per-user Linker sees the
    all-users install and moves itself the same way. No administrator is
    needed, since only their own files change.
  - If their per-user copy was newer, they are offered the update to that
    version through the prompt above.
- **Starting from Program Files:** a Linker started from Program Files
  never copies itself back to `%LOCALAPPDATA%`. Today's `EnsureInstalled`
  would, so it learns the second layout.
- **Going back to per user:** uninstall for all users, then start a
  downloaded `Linker.exe`.

## Two people signed in at once

- **One Linker each:** this already works. The single-instance lock is per
  sign-in session.
- **Control port (`9097`):** it already moves to a free port when it is
  taken. Each person's `daemon.json` holds their own address and token,
  and other accounts cannot read it.
- **Proxy port (`7890`, in the profile):** today the second person's Linker
  fails to start, saying another program has the port. This already
  happens with two per-user installs.
  - **New:** a profile created on first start picks the next free port
    when 7890 is taken. Existing profiles are not changed.
- **The proxy port is open to every account on the computer:** it listens
  on `127.0.0.1`, so another account could use someone else's lines. This
  is not new, and the docs will say so. Locking the port to one
  account needs proxy authentication, which the Windows system proxy
  cannot send. That is left for later.
- **System proxy:** it is a per-person setting (HKCU), so each person's
  points at their own Linker.
- **Enhanced mode (TUN):** routes are system-wide, so only one person can
  have it on at a time.
  - **How each person gets it:** with the Helper, which belongs to the one
    account it was installed for, or by running Linker elevated, which
    needs an administrator.
  - **Second person:** if a second person turns it on while another
    session has it on, they get a clear "enhanced mode is on for another
    account on this computer" instead of a failed start.
  - **Out of scope:** running it for several people at once.

## Building it

1. `internal/wininstall`:
   - an all-users layout: paths from Program Files, ProgramData and the
     common Start menu, with test-supplied folders;
   - telling which install the running program belongs to;
   - deciding what a per-user Linker does when an all-users install exists;
   - install, uninstall and moving across;
   - unit tests on every system for the decisions and paths, and Windows
     tests that write into temporary folders and a test registry key, as
     the per-user tests do.
2. `internal/update`:
   - the `--apply-update` step: staging, its own `SHA256SUMS` check,
     waiting for the requesting Linker to quit, the swap, and keeping the
     previous copy in ProgramData;
   - going back through it.
3. The app:
   - the Settings entry;
   - the shield and the "administrator needs to approve" state on the
     update row;
   - the "restart to use version X" state;
   - the second-session enhanced-mode message.
4. A Windows CI check. GitHub's Windows runners run elevated, so a CI job
   can do a real all-users install, start, update with a local file and
   fake sums, go back, and uninstall on a throwaway runner. A test on a
   real laptop with a real UAC prompt would come after that, and only if
   you agree.
5. Docs: `README.md` (installing for everyone) and `docs/windows-build.md`.

Open questions for review:
- Is a Settings entry plus `--install-all-users` enough, or does the
  person who asked want a choice on first start?
- Is a UAC prompt for each update acceptable on these computers, rather
  than a SYSTEM updater?
