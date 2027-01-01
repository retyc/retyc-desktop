# Configuration, files and command line

## Files

On Windows, everything lives in `%LOCALAPPDATA%\Retyc`:

| Path | Content |
|---|---|
| `config.yaml` | the settings, edited by "Settings…" in the menu of the icon |
| `vault\` | the login token and the unlocked key identity, sealed with a key of the TPM and DPAPI (DPAPI alone without a TPM) |
| `update.json` | the last release that a notification told of |
| `logs\agent.log` | the log (states and error classes; no secret, no file name) |
| `webview\` | data of the WebView2 of the window |

On macOS, they are in `~/Library/Application Support/Retyc`.

On Linux, they are in `~/.local/share/retyc-desktop` (`$XDG_DATA_HOME` when set), with the
same layout, without `webview\`; WebKitGTK keeps its own data in
`~/.local/share/com.retyc.desktop` and `~/.cache/com.retyc.desktop`.

## Settings

`config.yaml` uses the key names of retyc-cli (`doc/configuration.md` there),
for the keys that make sense on the desktop, plus a `desktop` section. A key
left out takes its default; an unknown key or a value out of bounds stops the
agent with a message (a development API never falls back to production
silently).

```yaml
api:
  base_url: https://api.retyc.com   # https only, http for localhost; changing it logs out
  concurrency: {upload: 4, download: 4}   # 1 to 32
  retry: {max_wait: 30s, max_attempts: 10}   # 1s to 10m, 1 to 100
desktop:
  autostart: true      # HKCU Run; a "dev" build never touches it
  explorer_menu: true  # "Send with Retyc" in Explorer (HKCU); a "dev" build never touches it
  update_check: true   # look for a newer release once a day; only a release does
```

The settings apply at once, without a restart; a transfer already running keeps the ones it
started with.

## Updates

To look for a newer release, the agent asks `github.com` for the latest one. GitHub sees the address
of the computer, the version of Retyc and the system, nothing of the account. Retyc only tells of the
release and opens its page: it downloads and installs nothing.

## Command line

On Windows (`retyc-desktop.exe`) and Linux:

- `retyc-desktop --send <path>...` opens a transfer with these files and folders, in the running
  agent when there is one: it is what "Send with Retyc" runs.
- `retyc-desktop --uninstall` removes that menu item, the start with the session, the login and the
  files of the agent but `config.yaml`, then exits: the Windows uninstaller runs it.
