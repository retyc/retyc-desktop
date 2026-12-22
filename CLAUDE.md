# CLAUDE.md — retyc-desktop

Go desktop application for the RETYC platform. Module: `github.com/retyc/retyc-desktop`. Go 1.27.

## Conventions

- Code comments in English. No `vendor/`.
- Commits only when the user allows it. Message: gitmoji shortcode + English imperative
  summary, as in retyc-cli (`:sparkles: Add the WebDAV probe`, `:memo: ...`, `:recycle: ...`).
- Design spec: `docs/specs/2026-11-20-retyc-desktop-design.md` (source of truth).
- The retyc-cli core is the module `github.com/retyc/retyc-cli/core`, pinned to a tag in `go.mod`
  (`pkg/dav`, used by `cmd/davprobe` only, comes from the root module `github.com/retyc/retyc-cli`:
  keep both at the same version). To work on both side by side, use an uncommitted `go.work`.
- Run `make lint-fix` after editing code.
