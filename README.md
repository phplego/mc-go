# mc-go

mc-go is a Go port of [GNU Midnight Commander](https://github.com/MidnightCommander/mc)
for Linux and macOS. It aims to preserve MC's two-panel interface, keyboard
shortcuts and configuration. The port is under development, with MC 4.8.33
as its compatibility reference.

## Safer local file operations

- **Overwrite confirmation.** If another program changes the destination
  while the F5 prompt is open, mc-go checks the file's identity, size and
  modification time again. If any differ, it stops the copy.
- **Cancelled copies.** Cancelling an overwrite leaves the original file
  intact, even after the transfer has started.
- **Hex editing.** The viewer applies all edits to a temporary file before
  replacing the original, so a failed write cannot leave half the edits
  in place.

Allow space for a complete replacement file. In the hex viewer, other
hard links keep pointing to the previous version.

## Local links and permissions

- **F4 editor.** When saving a file with multiple hard links in Quick save
  mode, choose Yes to detach the edited name, No to update all names, or
  Cancel to keep editing.
- **F5 copy.** Overwriting a hard link updates the other names. Copying
  onto a symbolic link to a regular file updates its target. The copy is
  staged first. An I/O failure during the final in-place write can leave
  partial contents.
- **F6 move.** A rename replaces the destination entry. Across filesystems,
  mc-go copies the data before removing the source.
- **Preserve attributes.** Local copies preserve special permission bits.
  When running as root, mc-go also restores the source owner and group.

## Faster navigation and search in the F3 viewer

| Action | MC 4.8.33 | mc-go |
| --- | ---: | ---: |
| F5 — jump to line 524,289 | 161 ms | 28 ms |
| F7 — case-sensitive search | 303 ms | 33 ms |
| F7 — case-insensitive search (default) | 297 ms | 93 ms |

Each time is the median of six runs on Linux x86-64 with a warm file cache,
from pressing Enter to seeing the result. The target was the word `unique`
8 MiB into a local ASCII log. The case-insensitive speedup depends on how
much ASCII text the viewer can skip before checking a possible match.

## Remote file operations

- **OpenSSH integration.** SFTP connections use the system SSH client
  and your existing SSH configuration, including `ProxyJump`,
  `ProxyCommand` and `Include`.
- **Remote editing.** Before saving, the built-in editor compares the
  remote file with the contents it opened. It detects changes even when
  the file size and modification time stay the same.
- **Safer SFTP writes.** mc-go uploads a temporary file in the same
  directory before replacing the destination. Overwriting an existing
  file requires the server to support the OpenSSH POSIX rename extension.
- **FTP compatibility.** If a server rejects `LIST` as unsupported and
  advertises `MLSD`, mc-go uses `MLSD` to list the directory.

## Build and run

Use Go 1.22 or later and keep the original `mc` on your `PATH` so mc-go
can find its data files. **Both programs share the same user settings.**

```sh
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o mc-go ./cmd/mc
./mc-go
```

## Tests

Run the Go tests from the repository root.

```sh
go test ./...
```

No remote account or running SSH server is required. SFTP tests use a
local OpenSSH subsystem when available. Some tests skip when optional
tools, dictionaries or MC data files are missing. Use `go test -v ./...`
to see which checks ran.
