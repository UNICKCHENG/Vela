Vela is a native desktop folder-sync app written in Go: a [MyGo](https://mygo.run/) UI over embedded rclone (Go module `vela`). It has no users yet, so state formats need no migration or compatibility code. Current targets are macOS and Windows. Leave the Android, iOS and Linux code in place, but don't adapt it.

## Commands

```sh
make app            # build and ad hoc sign build/Vela.app (macOS)
make try            # open the app on a temporary workspace with a simulated cloud (TestCloud:Demo)
make try-setup      # open first-run setup with a throwaway profile
make check          # go test -race -vet=all ./...
make check-macos    # adds -tags rcloneinterop: needs a standalone `rclone` on PATH
make check-scale    # 10k-file / 1 GiB sync test (VELA_SCALE=1)
make previews       # UI tests that save screenshots to build/previews (VELA_PREVIEW)
gofmt -l main.go cmd internal                     # CI fails on any output
go test -race -run '^TestName$' ./internal/syncer # single test
GOOS=windows go build ./... && GOOS=windows go vet ./...  # Windows check
```

CI runs gofmt and `go test -short -vet=all ./...` on macOS. Tests with the `rcloneinterop` build tag run only in `check-macos` and in the Release workflow.

## Architecture

Layers, top to bottom. A lower layer never imports a higher one.

- `internal/app`: the whole MyGo UI, app lifecycle, macOS Keychain and translations (`locales/*.json`, five languages). Network and filesystem work stays off the UI thread. State lives in `os.UserConfigDir()/Vela/embedded`.
- `internal/syncer`: `Service` owns tasks, scheduling, planning, transfers and recovery. One run (`runner.go`) works like this:
  1. `endpoint.open` opens both sides as rclone Fs. It checks the cloud marker `.vela.json` and, for an encrypted folder, wraps the cloud side in rclone crypt.
  2. `compare` (`plan.go`) diffs the current `Snapshot` against the task's last committed baseline (`Task.Base`) to produce a `Plan`. A risky plan stops in the `review` state. The user approves it by its `Digest`, and the run replans before starting.
  3. `apply` (`transfer.go`) first journals the planned operations to `<id>.pending`. It then runs them as rclone batches in bisync order: upload, download, remove. Downloads land in `.vela-staging`. Every replaced or removed file first moves to `.vela-history` (rclone `--backup-dir`).
  4. The run rescans both sides and commits the new baseline only if just the planned paths changed (`landed`/`consistent`).

  A `writer` semaphore lets only one run write at a time.
- `internal/engine`: the only package that imports rclone. It covers backends, OAuth login, the account vault (`accounts.conf`, sealed with the master password via NaCl secretbox), crypt keys, copy/move/delete, and config import and export.
- `internal/l10n`: errors below `app` are `l10n.New(key, english)` values. Their keys must exist in every `internal/app/locales/*.json`. Code below `app` holds no user-visible text.
- `internal/proxy`: the proxy every connection uses (system, none or custom). `internal/desktop`: the menu bar tray and window lifecycle. `internal/update`: Vela's own GitHub-release updater. It stays separate from rclone.
- `cmd/icon` and `cmd/notices` generate the app icon and `THIRD_PARTY.txt`.

## Rules

- Build on rclone's native mechanisms, following rclone and bisync semantics (crypt Fs, `--files-from`, `--backup-dir`, filters, accounting). If a feature fights rclone, change Vela's design rather than wrapping or reimplementing rclone. Only the safety and readability of existing data override this.
- Decisions about when to copy, replace or remove a file belong in the planner. Sync changes need a regression test beside the affected code.
- User-facing text changes go into all five locale files. A behavior change updates `README.md`, `docs/recovery.md` and the translated docs (`docs/README.*.md`, `docs/recovery.zh-Hans.md`) in the same change.
- Whenever you notice stale content in `README.md`, `CONTRIBUTING.md` or `docs/`, fix it.
- A release needs the same version in `mygo.json` and `packaging/macos/Info.plist`. An rclone upgrade must also update the archive and digest in `.github/workflows/release.yml`. See `CONTRIBUTING.md`.
