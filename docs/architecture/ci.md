# CI, verification, and prebuilts

How local checks, CI workflows, caches, pull request triage, prebuilt native binaries, and website paths work together. Read this before changing `.github/workflows/`, build caching, cross-target tests, or prebuilt manifests.

## Local checks and shared machines

Run `go tool nsgo check` and `go tool nsgo test` from the repository root rather than calling `go vet`, `go test`, `go build`, or `go run` directly. Extend the `nsgo` tool when a repository workflow needs capability it lacks. Setup lives in [Contributing](../public/en/contributing.md) and supported Go versions live in [Go versions](../go-versions.md).

- Test only the packages you changed while iterating (for example `go tool nsgo test ./core/...`), and run `./...` once before opening a pull request; never run overlapping full runs on a shared machine.
- Vet other targets only when changing platform code, passing all targets in one `go tool nsgo check -target a,b -jobs n` call instead of sequential checks.
- Rebase onto `main` before opening the pull request rather than repeatedly mid-task, since a newer `core` recompiles every dependent package.

## Keeping tests and caches scoped

Default `test` and `check` runs (including CI's per-platform `./...`) build only the host target. `NSGO_FULL_MATRIX=1` enables cross-target and tag-matrix checks.

- Declare cross-target, tag-set, or multi-module tests with `fullmatrix.Needs` (listing the owning job's target first); `fullmatrix.Guard` fails runs that build undeclared targets.
- Add each new target or tag combination once to the covering job's `NSGO_FULL_MATRIX` list in `test.yml` or `check.yml`'s `-target` lists; `TestCrossTargetTestsRunInCI` fails unscheduled tests.
- Pull request scope is computed by `.github/scripts/changes.sh` and `scoped.sh` (`TestChangeScope`): shared code (`core`, `base`, `ui`, `cmd/nsgo`, `go.mod`) runs all jobs, single-platform code runs its own, and docs-only changes run only `Test (packages)`.
- Never pass a run-varying `GOTMPDIR`, temporary path, or environment variable to a `go` command or test binary (`TestRunTestsCachesTempDirTests`), as it busts Go's test cache key.
- Tests that run `go` commands against packages their binary does not import must call `fullmatrix.Inputs` (`keyOnNSGo` in `cmd/nsgo`) so cached results invalidate when those sources change.
- Append to `GOFLAGS` (`goFlagsWith` in tests) instead of replacing it, preserving caller flags such as `-trimpath`.
- Set `GOEXPERIMENT` (such as `nojsonv2`) only for release artifacts and mini programs; `test`, `check`, and `vet` use standard Go defaults.

## Workflows and caches

The organization shares 20 standard runners; `test.yml` Linux tests, Gallery (web), `check.yml` vets, and most other jobs run on Blacksmith (`blacksmith-*` labels in `.github/actionlint.yaml`).

| Workflow | Trigger and scope |
| --- | --- |
| `test.yml` | Runs each OS's suites in parallel: Linux packages + native Linux (long suites on separate X displays), Windows in 3 shares, and Gallery (web) + browser suites. Gates `test` and `windows` require every part (`TestTestChecksRequireEveryPart`). |
| `apple.yml` | Runs required `Apple / apple` and `Apple / apple-native` (`apple-tests.yml`) on macOS for `apple_own` PRs once auto-merge is on (`gh pr merge --auto --rebase`), and on `main` at most every 3 h on GitHub's free Macs via `renew-caches.yml` (failures open "Apple tests fail on main"). Run `gh workflow run apple.yml --ref <branch>` to test shared code on macOS early. |
| `check.yml` | Three parallel Linux vets: primary (formatting, primary non-Apple targets, link tests, previous Go minor), secondary architectures, and tag sets (Android host dev, `nsgo_noupdates`, `nojsonv2` release). Docs-only PRs skip vets. |
| `daily-test.yml` | Nightly full run (`all-jobs`): adds Windows IME tests, Android emulator, Apple simulators (iPhone + iOS 18 backend, iPad/watchOS), macOS live-window tests, stress loops, and performance scenarios. |
| `quality.yml` | Merge group or manual: validates workflows, dependencies, backend duplication, and public API stability (`tools/apidiff`). |
| `cache.yml` | Saves shared Go, package, and download caches on `main`; `renew-caches.yml` triggers it at most every 3 h as `main` moves. Keep one cache generation under 20 GB (Blacksmith evicts past 25 GB). |
| `codeql.yml`, `go-versions.yml` | Daily scans on `main`: CodeQL security scan, next Go minor certification, reachable vulnerability checks, and Go floor update issues. |
| `release-assets.yml`, `nightly.yml`, `release.yml` | Builds prebuilt `nsgo` archives; `nightly.yml` cuts `vX.Y.(Z+1)-nightly.YYYYMMDD` at 20:07 UTC when `main` advances (pruning old GitHub releases, never tags); `release.yml` runs full `test.yml` before tagging `vX.Y.Z` and publishing `CHANGELOG.md` notes. |
| `pr-triage.yml` | Labels PRs from the `Local CI` block (`local-ci-pass`, `local-ci-fail`, `local-ci-skipped`) and flags `fix` PRs lacking tests (`needs-regression-test`) unless a `No test:` line explains why. |

## Pull request declarations

Fill the `Local CI` block in the PR template for the pushed commit: pushed SHA, `main` base SHA, each command with exit code (`→ N`), overall result (`pass` requires all zero exit codes), and what a local host run cannot cover.

A `fix` PR adds a regression test (`_test.go`, `testdata` fixture, or `internal/moduletest` check) that fails without the fix. When only a real device, IME, or GPU device loss reproduces the bug, add a `No test: <reason>` line in the PR body.

## Prebuilt native artifacts

`libghostty-vt` and the Android runtime (`classes.dex`, `classes.jar`) are prebuilt into immutable `prebuilt-*` GitHub prereleases and pinned by SHA-256 manifests (`internal/prebuilt/ghostty.txt`, `internal/platform/android/runtime/prebuilt.txt`), never committed to Git ([pure-go-first](../decisions/2026-12-11-pure-go-first.md)).

- **`libghostty-vt`:** Run `go run ./tools/libghostty`, then with `-publish`, in the PR that changes the binding.
- **Android runtime (releases):** PRs change only Java source (CI tests a fresh build). `go run ./tools/changelog release X.Y.Z` dispatches `android-runtime.yml` on `main` when Java or `build.sh` changed and pins the manifest in `chore/release-X.Y.Z`.
- **Android runtime (between releases):** Run `build.sh` on `main`, run `go run ./tools/changelog publish-runtime`, and merge the manifest via `bot/android-runtime` (also used with `-no-runtime`).

## Website paths

[nsgo-website](https://github.com/nsgo-dev/nsgo-website) (`nsgo.dev`, community posts, `install.sh`) reads `docs/public/`, `benchmark/results/`, `examples/gallery`, and `examples/previews` directly from this repository. Keep those paths stable and make site changes in `nsgo-website`.
