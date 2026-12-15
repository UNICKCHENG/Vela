# Contributing to Vela

[Project overview](README.md) · [Recovery and data safety](docs/recovery.md) · [MIT License](LICENSE)

A useful contribution can be as small as a reproducible sync issue, a clearer button label or a correction to a recovery step. English is the working language for issues, pull requests, code comments and shared documentation. Write localized copy for the people who will use it.

## Report a problem

Search existing issues first. For a new issue, choose **Settings → Copy Version Info** in Vela and paste the result. It includes the app version, short Git revision when available, macOS version, CPU architecture, rclone, MyGo and Go versions. A `-dirty` suffix indicates local edits at build time. Mention the storage provider separately. For a sync issue, describe the direction, schedule, encryption mode and which side changed. Give the shortest steps you can reproduce, followed by the expected and actual results.

Use temporary files and invented names. Remove account names, private paths, bucket names and identifying details from screenshots. Never attach a real `rclone.conf`, account vault, configuration export, token, callback URL or password.

If you suspect credential exposure or a security vulnerability, contact the maintainers privately before posting details. For possible data loss, pause the task and preserve both copies before attempting to reproduce it.

## Run a local build

Start from a fork or a checkout of the repository. Create a short-lived branch for one change. Use the Go toolchain declared in [go.mod](go.mod) and the Xcode Command Line Tools for macOS. The Go module pins MyGo and rclone. The desktop app builds without installing either command-line tool.

| Command | Result |
| --- | --- |
| `make app` | Build and ad hoc sign `build/Vela.app`. |
| `make try` | Build and open a fresh local workspace with a simulated cloud. |
| `make try-setup` | Open first-run setup with an empty profile that is removed on quit. |
| `make dmg` | Create and verify a macOS disk image and write its SHA-256 checksum. |

## Find the right package

| Location | Responsibility |
| --- | --- |
| [main.go](main.go) | Native application entry point |
| [internal/app](internal/app) | MyGo views, interaction, accessibility, translations and assets |
| [internal/syncer](internal/syncer) | Folder access, plans, scheduling, verification and recovery |
| [internal/engine](internal/engine) | Embedded rclone backends, authorization, configuration and encryption |
| [internal/l10n](internal/l10n) and [internal/proxy](internal/proxy) | Message keys for user-visible errors and the proxy every connection uses |
| [internal/desktop](internal/desktop) and [internal/update](internal/update) | Menu bar panel and window lifecycle, and the GitHub release updater |
| [cmd](cmd) | Icon generation and third-party license collection |
| [packaging/macos](packaging/macos) and [scripts](scripts) | Application metadata, localized permission prompts and disk images |

Prefer rclone's existing backend, authentication and encryption support. Keep decisions about when to copy, replace or remove a file in the sync planner. Keep network and filesystem work off the UI thread.

## Verify your change

Run the checks relevant to your change. Describe what you ran and what you could not verify.

```sh
gofmt -l main.go cmd internal
make check
```

`make check` runs all Go vet checks and tests with the race detector. Some tests start temporary loopback servers. To run the release suite, put a standalone `rclone` executable on `PATH` and run `make check-macos`. This also checks configuration interoperability, a local S3 server and simulated OAuth callbacks. No cloud account is required.

Two additional checks are available locally on demand.

| Command | When to use it |
| --- | --- |
| `make check-scale` | Exercise sync with 10,000 small files and a 1 GiB file after changes to scanning or transfers. |
| `make previews` | Run the UI tests and save screenshots to `build/previews/` for visual review. |

For sync changes, add a regression test beside the affected code. Use the same `make try` window for all four steps of this recovery check.

1. Create an encrypted sync using `Local` and `TestCloud:Demo`. Use a disposable password and confirm the first transfer.
2. Remove the task in its details view. Keep the test window open so the temporary workspace stays the same.
3. Add a sync for the existing `Demo` folder with the empty `Restore` folder. Enter the same password and review the download.
4. Compare `Restore/Hello.txt` with `Local/Hello.txt`. A wrong password should never start a transfer.

For UI changes, check the 930 × 620 desktop window, keyboard navigation, light and dark appearance, and all five languages. For documentation changes, check relative links and preview the rendered Markdown.

To test the updater against the latest published installer for your platform, run `VELA_TEST_RELEASE=1 go test -count=1 -run TestPublishedInstaller ./internal/update`. This optional test downloads and verifies the installer in a temporary directory without opening it. Normal tests use local fixtures.

## Continuous integration

The read-only [CI workflow](.github/workflows/ci.yml) handles pull requests and manual test builds. The [Release workflow](.github/workflows/release.yml) runs independently on version tags. Each eligible event uses one Apple Silicon runner. Go dependencies and build outputs are cached.

| Event | What runs |
| --- | --- |
| Open, reopen or update a non-draft PR targeting `main`, or mark it ready for review | Check formatting, run `go test -short -vet=all ./...`, then vet the Windows build. This covers the native UI, sync decisions, encryption and recovery without building an installer. A newer run for the same PR cancels the previous one. |
| Draft PR or a PR changing only Markdown, documentation images or `.gitignore` | No runner. |
| Push to any branch, including merging a PR into `main` | No workflow. Use a PR for changes that need automated review. |
| Manual run | Run the core checks and build a test DMG and Windows executables. No release is published. |
| Push a version tag | Run the full release checks, build the DMG and the Windows executables, and publish the release. |

For a test installer, select **Actions → CI → Run workflow** and choose a branch. Download `vela-macos-arm64` from the run summary within three days.

## Publish a release

Only the Release job has write access. It checks the version before installing dependencies, verifies the Go modules and runs `make check-macos` with a checksum-verified standalone rclone. When upgrading rclone, update the archive and digest in `release.yml` along with the Go module. The same job builds and verifies the Apple Silicon DMG, cross-compiles the Windows x64 and Arm64 executables with their license notices, confirms the tag still points to the tested commit, then [creates a GitHub Release](https://cli.github.com/manual/gh_release_create) with the installers and their SHA-256 files.

GitHub generates the changelog from merged pull requests. Use descriptive PR titles. The release opens with a brief description of Vela and installation guidance, even when there are no merged PRs.

1. Set `version` in [mygo.json](mygo.json) and `CFBundleShortVersionString` in [Info.plist](packaging/macos/Info.plist) to the same numeric version. Merge the change and check out the exact commit you intend to release.
2. Test the packages locally with `RELEASE_TAG=v0.1.0-rc.1 make dmg exe`, substituting the intended tag. A tag must match the numeric version. Append `-alpha.1`, `-beta.1` or `-rc.1` for a numbered prerelease. Prereleases are excluded from Latest.
3. Push one annotated tag. The following example publishes a **prerelease**. For a stable release, use the numeric tag alone, for example `v0.1.0`.

```sh
git tag -a v0.1.0-rc.1 -m "Vela 0.1.0 release candidate 1"
git push origin refs/tags/v0.1.0-rc.1
```

If a run fails, inspect the job log and check for a partial draft in Releases before retrying. Use a new version for a published fix. Keep published tags and assets unchanged.

## Update the documentation and translations

- Keep [README.md](README.md) and [the recovery guide](docs/recovery.md) current. Update the affected [Simplified Chinese](docs/README.zh-Hans.md), [Traditional Chinese](docs/README.zh-Hant.md), [Japanese](docs/README.ja.md) and [Korean](docs/README.ko.md) instructions in the same change.
- Match the menu labels in [the translation catalogs](internal/app/locales). Preserve placeholders and use the locale's own terminology, plural rules, punctuation and date formats. Keep user paths and provider names intact.
- To refresh the README screenshots, run the commands below on macOS. Review the images before committing. The five screenshots use the native dark appearance and sample data.

```sh
mkdir -p build/previews
VELA_PREVIEW="$PWD/build/previews" go test -count=1 -run '^TestActivityPreview$' ./internal/app
cp build/previews/vela-*.png docs/images/
```

## Open a pull request

1. Explain the user-visible problem and the change. Link the issue if one exists.
2. Include test results and relevant platform details. For UI changes, include a screenshot with sample data. For changes to stored state or encryption, describe how existing folders can still be recovered.
3. Review the diff for unrelated edits, personal paths, credentials and generated build output. Include any new third-party notices and keep the original attribution.

Vela uses the [MIT License](LICENSE). Only submit material you have permission to contribute under its terms. For distributions, keep `LICENSE`, `NOTICE.txt` and `THIRD_PARTY.txt` together with the app. The macOS build includes all three in the app bundle.
