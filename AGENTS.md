# NSGo

NSGo is a cross-platform native UI engine in Go ported from NSH. Read [ARCHITECTURE.md](ARCHITECTURE.md), relevant `docs/architecture/` subjects, and `docs/decisions/` before coding.

## Principles

- Keep `../nsh` read-only at its latest release tag as reference; write idiomatic Go, record departures in the owning subject, and keep tests independent of NSH ([NSH](docs/architecture/nsh.md)).
- Assume only macOS, Xcode, and Go on user machines; never hand-write C, and follow [pure-go-first](docs/decisions/2026-12-11-pure-go-first.md) and [Pure Go FFI](docs/architecture/pure-go-ffi.md) for exceptions.
- Check whether other backends need the same change; update them or open a labelled [GitHub issue](https://github.com/nsgo-dev/nsgo/issues).
- Keep imports within [Boundaries](ARCHITECTURE.md#boundaries) (`layering_test.go`) and give each API one home (`core`, `base`, `ui`, `mobile`, `desktop`). Name the owning package in `core`'s doc comment when `core` implements its API.
- Keep `base` unstyled and `ui` product-neutral, sharing behavior in `base`; follow [UI conventions](docs/architecture/ui-conventions.md).
- Write hand-edited configuration files in YAML, never JSON.
- Prioritize clean pre-1.0 APIs over compatibility: break when simpler and forward pure renames with `//go:fix inline` for one minor release ([decision](docs/decisions/2026-12-18-pre-1-api-breaking-and-gofix.md)).
- Never change control size or presentation implicitly by device ([decision](docs/decisions/2026-11-12-explicit-device-adaptation.md)).
- Preserve native input feel, imitate platform-native views consistently, and render web as a desktop app ([decision](docs/decisions/2026-12-09-native-input-and-desktop-web.md)).

## Working with the user

- Work in a dedicated Git worktree, never the main checkout.
- Confirm before choosing an answer to an [open question](ARCHITECTURE.md#open-questions).
- Commit as you go; once checks pass, push and open a PR. Sync branches by rebasing and push with `--force-with-lease`.
- Explicit requests to publish a named version authorize the release commit, tag, and pushes; preparing releases or editing docs does not.

## Verification

- Run `go tool nsgo check` and `go tool nsgo test` from the repo root, never `go vet`, `go test`, `go build`, or `go run` directly. See [Contributing](docs/public/en/contributing.md), [Go versions](docs/go-versions.md), and [CI](docs/architecture/ci.md).
- Keep local runs small on shared machines: test changed packages while iterating, run `./...` once before opening a PR, and vet touched platforms in one `go tool nsgo check -target a,b -jobs n` call.
- Fill the PR template's `Local CI` block (pushed SHA, `main` base, each command's `→ N` exit code, result, uncovered scope). Every `fix` PR adds a regression test or a `No test:` reason.

## Documentation

- Update a document only when a fact its reader needs changes; avoid labels restating headings or values.
- Write only what code and comments cannot show (purpose, boundaries, reasons); mark unimplemented designs as goals or open questions.
- Keep each document within its budget, trim over-budget files in the same change, and repair touched documents instead of appending.
- Search `docs/decisions/` before costly choices; add or update a `YYYY-MM-DD-<topic>.md` note naming the decider (`Decided by: <Name>`) only when alternatives were weighed, it may be reopened, and reversal is costly.
- Do not turn decisions into tests or over-test: add tests only for behavior whose failure matters and existing tests miss.
- Track planned work and platform gaps in GitHub Issues, never roadmap files.
- Record user-visible outcomes as one-sentence bullets (≤120 chars excluding references) in [`changelog.d/`](changelog.d/README.md), never in `CHANGELOG.md`; releases rewrite `CHANGELOG.md` with flat `###` headings and no `## [Unreleased]`.
- Keep `README.md` and `docs/readme/README.*.md` equivalent; everything else is English. Keep `docs/public/` and `skills/nsgo/` current with code changes on the code branch.
