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
make build           # host platform
make build-windows   # retyc-desktop.exe (windows/amd64)
make test
make lint
```

## Design

See the [design specification](docs/specs/2026-11-20-retyc-desktop-design.md).

## License

[MIT](LICENSE) - © Retyc / TripleStack SAS
