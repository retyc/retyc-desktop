<p align="center"><img width="200" src=".media/Retyc_Logo_Blue.png" alt="Retyc logo" /></p>

<p align="center">
  <a href="https://github.com/retyc/retyc-desktop/releases/latest"><img src="https://img.shields.io/github/v/release/retyc/retyc-desktop" alt="Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License: MIT" /></a>
</p>

# Retyc Desktop

> Official desktop client for [Retyc](https://retyc.com): mount your Retyc datarooms as a drive.

**Work in progress.** Windows comes first; macOS and Linux follow.

## Build

The module depends on the core of [retyc-cli](https://github.com/retyc/retyc-cli),
which must be checked out next to this repository (see the `replace` directive
in `go.mod`):

```
dev/
├── retyc_cli/
└── retyc-desktop/
```

Then:

```bash
make build                 # host platform (the agent runs on Windows only for now)
make build-windows         # retyc-desktop.exe (windows/amd64, no console, as released)
make build-windows-debug   # retyc-desktop-debug.exe (console, Wails debug mode)
make test
make lint
make icons                 # regenerate the icons from .media/ (ImageMagick)
```

The Windows agent builds without cgo (Wails v3). It needs WinFsp installed on
the machine to mount the drive, and the WebView2 runtime (part of Windows 11).

## Files of the agent (Windows)

Everything lives in `%LOCALAPPDATA%\Retyc`:

| Path | Content |
|---|---|
| `config` | optional settings, see below |
| `vault\` | the login token and the unlocked key identity, sealed with DPAPI (current user) |
| `logs\agent.log` | the log (states and error classes; no secret, no file or dataroom name) |
| `webview\` | data of the WebView2 of the window |

The settings file is made of `key = value` lines (`#` starts a comment). It is
meant for development; there is no setting in the interface:

```ini
# The Retyc API (production by default). https only, http for localhost.
api_url = https://api.example.test
# Launch the agent when the user logs in (default true). A "dev" build is
# never registered.
autostart = false
```

An invalid file stops the agent with a message: a setting meant for a
development API never falls back to production silently.

## Design

See the [design specification](docs/specs/2026-11-20-retyc-desktop-design.md).

## License

[MIT](LICENSE) - © Retyc / TripleStack SAS
