<p align="center"><img width="200" src=".media/Retyc_Logo_Blue.png" alt="Retyc logo" /></p>

<p align="center">
  <a href="https://github.com/retyc/retyc-desktop/releases/latest"><img src="https://img.shields.io/github/v/release/retyc/retyc-desktop" alt="Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License: MIT" /></a>
</p>

# Retyc Desktop

> Official desktop client for [Retyc](https://retyc.com): send and receive end-to-end encrypted transfers.

**Work in progress.** Windows, macOS and Linux; transfers only.

## Install

Download the file for your system from the
[releases](https://github.com/retyc/retyc-desktop/releases):

| System | File | |
|---|---|---|
| Windows 11 | `.msi` | no administrator rights needed |
| macOS 13 or later | `.dmg` | blocked at the first opening: [what to do](docs/install.md#macos) |
| Ubuntu | `.deb` | `sudo apt install ./retyc-desktop-linux-amd64.deb` |
| Fedora | `.rpm` | `sudo dnf install ./retyc-desktop-linux-amd64.rpm` |

Then right-click files or folders and choose "Send with Retyc".

## Documentation

- [Install, update and remove](docs/install.md)
- [Verify a download](docs/verify-download.md)
- [Configuration, files and command line](docs/configuration.md)
- [Build, CI and releases](docs/development.md)

## Build

```bash
make build   # host platform
make test
make lint
```

The other targets are in [docs/development.md](docs/development.md).

## License

[MIT](LICENSE) - © Retyc / TripleStack SAS
