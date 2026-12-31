<p align="center"><img width="200" src=".media/Retyc_Logo_Blue.png" alt="Retyc logo" /></p>

<p align="center">
  <a href="https://github.com/retyc/retyc-desktop/releases/latest"><img src="https://img.shields.io/github/v/release/retyc/retyc-desktop" alt="Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License: MIT" /></a>
</p>

# Retyc Desktop

> Official desktop client for [Retyc](https://retyc.com): mount your Retyc datarooms as a drive.

**Work in progress.** Windows and macOS (transfers only, no drive); Linux follows.

## Build

The module depends on the core of [retyc-cli](https://github.com/retyc/retyc-cli)
(`github.com/retyc/retyc-cli/core`), at the tagged version pinned in `go.mod`.

```bash
make build                 # host platform (the agent runs on Windows and macOS only for now)
make build-windows         # retyc-desktop.exe (windows/amd64, no console, as released)
make msi                   # dist/retyc-desktop-windows-amd64.msi, unsigned (needs wixl: apt install wixl)
make macos-app             # dist/Retyc.app (amd64, or ARCH=arm64); from Linux too, to be signed on the Mac
make macos-dmg             # dist/retyc-desktop-macos-universal.dmg, on a Mac only
make build-windows-debug   # retyc-desktop-debug.exe (console, Wails debug mode)
make test
make lint
make icons                 # regenerate the icons from .media/ (ImageMagick)
```

`make msi` and `make goreleaser` (a local snapshot of the release: archives,
installer and checksums in `dist/`) need `wixl`, which builds the installer from
`packaging/windows/retyc-desktop.wxs`:

```bash
sudo apt install wixl      # Debian, Ubuntu
sudo dnf install msitools  # Fedora
```

`make goreleaser` also leaves the macOS applications in
`dist/retyc-desktop-macos-<arch>-unsigned.tar.gz`, to try on a Mac after
`codesign --force --sign - Retyc.app`; run on a Mac, it makes the `.dmg`. The
release only has the `.dmg`, which a macOS runner of the CI makes.

Without `wixl`, goreleaser stops with `wixl: not found`, on purpose: a release never
goes out without its installer.

The Windows agent builds without cgo (Wails v3). It needs the WebView2 runtime
(part of Windows 11).

The installer needs no administrator rights: it puts the agent in
`%LOCALAPPDATA%\Programs\Retyc` with a shortcut in the Start menu, replaces an
older version (closing the agent and starting it again), and starts the agent
unless it runs silently (`msiexec /i <file> /qn`). Uninstalling ends the login on
the server when it can be reached, and removes the data of the agent (below) but
`config.yaml`; an update keeps everything. It does not install WinFsp.

The drive is off by default. Set the environment variable
`RETYC_DESKTOP_MOUNT=1` before the agent starts to mount it (Windows only); it
then needs WinFsp installed on the machine.

## Verify a download

The Windows installer and executables are not signed, and the ad hoc signature of the macOS
application names nobody. What vouches for a download is the checksum file of its release,
`retyc-desktop_sha256_checksums.txt`, signed by the release workflow of this repository. Install
[cosign](https://docs.sigstore.dev/cosign/system_config/installation/) 3, then download from the
same [release](https://github.com/retyc/retyc-desktop/releases) your file, the checksum file and
`retyc-desktop_sha256_checksums.txt.sigstore.json`. In the commands below, replace `vX.Y.Z` with the
tag of that release: cosign then also refuses the files of another one.

Windows (PowerShell), for the installer (the archives are `retyc-desktop-windows-amd64.zip` and
`retyc-desktop-windows-arm64.zip`):

```powershell
$version = "vX.Y.Z"
$file = "retyc-desktop-windows-amd64.msi"

cosign verify-blob retyc-desktop_sha256_checksums.txt `
  --bundle retyc-desktop_sha256_checksums.txt.sigstore.json `
  --certificate-identity "https://github.com/retyc/retyc-desktop/.github/workflows/release.yml@refs/tags/$version" `
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com"

# Only after "Verified OK". Must print True.
$line = Select-String -Path retyc-desktop_sha256_checksums.txt -SimpleMatch "  $file"
(Get-FileHash $file -Algorithm SHA256).Hash -eq $line.Line.Split(" ")[0]
```

macOS:

```bash
version=vX.Y.Z

cosign verify-blob retyc-desktop_sha256_checksums.txt \
  --bundle retyc-desktop_sha256_checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/retyc/retyc-desktop/.github/workflows/release.yml@refs/tags/$version" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" &&
grep '  retyc-desktop-macos-universal.dmg$' retyc-desktop_sha256_checksums.txt | shasum -a 256 -c -
```

It must print `Verified OK`, then `retyc-desktop-macos-universal.dmg: OK`. Do not open a file that
fails either check.

## Install on macOS

macOS 13 or later, Intel or Apple Silicon. [Verify the download](#verify-a-download), then open
the `.dmg` and drag Retyc to Applications. The releases are not signed by an Apple developer account
yet, so macOS blocks the first opening:

1. Open Retyc, and close the message that it cannot be opened.
2. In System Settings > Privacy & Security, click "Open Anyway" next to Retyc.

After an update, macOS asks for this again, and once for the password of the session, to let the new
version read its key in the keychain: choose "Always Allow".

Retyc lives in the menu bar. "Send with Retyc" is in the menu of the files and folders of the
Finder. The start with the session appears as "open" in System Settings > General > Login Items.
To remove Retyc: log out from its menu, untick "Open at login" in its settings, quit, then
put it in the Trash. Its files are in `~/Library/Application Support/Retyc`.

The interface is in French when the system is, in English otherwise; there is no setting for it.

## Command line (Windows)

`retyc-desktop.exe --send <path>...` opens a transfer with these files and
folders, in the running agent when there is one: it is what "Send with
Retyc" runs. `--uninstall` removes that menu item, the
start with the session, the login and the files of the agent but `config.yaml`
and `Unsent`, then exits: the uninstaller runs it.

## Files of the agent (Windows)

Everything lives in `%LOCALAPPDATA%\Retyc`:

| Path | Content |
|---|---|
| `config.yaml` | the settings, edited by "Settings…" in the menu of the icon |
| `state.json` | what the agent remembers by itself (the last drive letter, the spool directories it used) |
| `vault\` | the login token and the unlocked key identity, sealed with a key of the TPM and DPAPI (DPAPI alone without a TPM) |
| `logs\agent.log` | the log (states and error classes; no secret, no file or dataroom name) |
| `spool\` | files being written, decrypted while they are sent (default of `mount.spool_dir`) |
| `Unsent\` | files of the drive that could not be sent, in clear; yours to move or delete, nothing removes them |
| `webview\` | data of the WebView2 of the window |

`config.yaml` uses the key names of retyc-cli (`doc/configuration.md` there),
for the keys that make sense on the desktop, plus a `desktop` section. A key
left out takes its default; an unknown key or a value out of bounds stops the
agent with a message (a development API never falls back to production
silently). The file of the first version (`config`, `key = value`) is migrated
once and kept as `config.old`.

```yaml
api:
  base_url: https://api.retyc.com   # https only, http for localhost; changing it logs out
  unsafe_write: false
  concurrency: {list: 4, upload: 4, download: 4}   # 1 to 32
  retry: {max_wait: 30s, max_attempts: 10}         # 1s to 10m, 1 to 100
cache:            # memory only
  ttl: 1m         # at least 1s
  max_stale: 0s   # 0 (the desktop default) or at least 1s
  negative_ttl: 1s
mount:
  read_only: false
  spool_dir: ""        # empty: %LOCALAPPDATA%\Retyc\spool
  drain_timeout: 5m    # 0: do not wait for the uploads at unmount
  local_files: [".*.swp", ".*.swx", "*~", "4913"]   # names never sent, any case; ["none"]: no pattern
desktop:
  autostart: true      # HKCU Run; a "dev" build never touches it
  explorer_menu: true  # "Send with Retyc" in Explorer (HKCU); a "dev" build never touches it
  drive: auto          # or a letter, "R:"
```

The settings read at the mount (cache, read only, local files, spool
directory, drive letter, `unsafe_write`, `retry`, list and upload concurrency)
apply at the next mount; the screen offers to remount (refused while files are
open for writing, like a logout). The others apply at once.

The spool directory is created when missing and checked writable at each
mount and at each save of the settings; the `retyc-spool-*` files a crash left
there (decrypted content) are removed when the agent starts. A `mount.spool_dir`
of your own is not written to directly: the agent creates
`retyc-desktop-spool-<id>` in it, closed to the other accounts (a volume without
access lists, FAT or exFAT, is refused), and removes files from there only. Local files
(`mount.local_files`) are lost at the unmount: a logout, a remount or an exit
asks first when some hold data; a pattern that matches ordinary documents
(`*`, `*.docx`…) is refused.

The Windows resources of the exe (icon, version, manifest) are
`rsrc_windows_*.syso`, generated by `make winres` (`scripts/winres`); the
release stamps its own version.

## CI and releases (maintainers)

| Workflow | When | What |
|---|---|---|
| `main.yml` | the code changes | vet, lint, tests (Linux, Windows and macOS), govulncheck, build |
| `package-check.yml` | the packaging changes, or by hand | macOS disk image, snapshot, then start of the application on macOS, install and removal of the `.msi` on Windows |
| `release.yml` | a `v*` tag | both of the above, then goreleaser publishes the release |

On a branch or a pull request, the macOS jobs only run when the change concerns macOS
(`scripts/ci-needs-macos.sh`); on `master`, for a release or by hand, they always do.

To release, create the release on GitHub with a new `vX.Y.Z` tag (`vX.Y.Z-rc1` for a
pre-release): the workflow adds the archives, the installer and the checksum file, signed with
cosign. The Windows executables are not signed yet.

The macOS disk image (`retyc-desktop-macos-universal.dmg`, Intel and Apple Silicon) is signed and
notarized when these repository secrets are set. Without them it is only signed ad hoc, and macOS
blocks the application until the user allows it in the System Settings.

| Secret | Content |
|---|---|
| `MACOS_CERTIFICATE` | the "Developer ID Application" certificate with its key, `.p12` in base64 |
| `MACOS_CERTIFICATE_PASSWORD` | the password of the `.p12` |
| `MACOS_NOTARY_KEY` | an App Store Connect API key, the text of the `.p8` |
| `MACOS_NOTARY_KEY_ID`, `MACOS_NOTARY_ISSUER` | the identifiers of that key |

## Design

See the [design specification](docs/specs/2026-11-20-retyc-desktop-design.md).

## License

[MIT](LICENSE) - © Retyc / TripleStack SAS
