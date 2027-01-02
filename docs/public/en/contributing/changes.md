---
title: Making a change
description: "What a pull request to NSGo needs: every backend, tests, docs and a changelog line."
group: Contributing
order: 112
---

## Before you start

Open an issue or discussion for anything bigger than a fix, to agree on the design first. Open questions are decided in [ARCHITECTURE.md](https://github.com/nsgo-dev/nsgo/blob/main/ARCHITECTURE.md#open-questions).

## Every backend

A change in one backend usually belongs in the others. Make it on every target, or open an [issue](https://github.com/nsgo-dev/nsgo/issues/new) for the gap, labelled with its platform.

## Checks

```sh
go tool nsgo check   # vet every package
go tool nsgo test    # every package's tests
```

Add a test for what you change, and run the [gallery](../contributing.md#the-gallery) on the platforms you touched. Format with `gofmt`; CI fails on unformatted files.

## The pull request

1. Title it as a Conventional Commit, such as `fix(linux): keep the caret after a paste`; it becomes the squash commit.
2. Fill the template: targets touched, before and after screenshots, checks run.
3. Fill the `Local CI` block: the commit you pushed, its `main` base, each command with its exit code as `→ N`, the result, and what a local run cannot cover.

A bot labels the pull request `local-ci-pass`, `local-ci-fail` or `local-ci-skipped` from that block. Required checks still decide the merge.

A `fix` that changes code without changing a test (a `_test.go` file, a `testdata` fixture or `internal/moduletest`) is labelled `needs-regression-test` until it adds one, or until its body has a line starting `No test:` that says why, such as a bug only a real device, an input method or GPU device loss shows. The label never blocks the merge.

## Docs and the changelog

- Update the document whose facts change: `docs/architecture/` for how NSGo works, `docs/decisions/` for costly settled choices, and `docs/public/` for how apps use it ([Docs and the website](docs.md)).
- Keep `README.md` and `docs/readme/README.zh-CN.md` equivalent.
- Record what users can see as one line, such as `(#12 by @you)`, in a file of its own in `changelog.d/` under its heading, such as `### Fixed` ([format](https://github.com/nsgo-dev/nsgo/blob/main/changelog.d/README.md)).
- Put changes that make apps edit their code under `### Breaking`, saying how to update. Public packages are classified in [`api-stability.yaml`](https://github.com/nsgo-dev/nsgo/blob/main/api-stability.yaml), and CI checks incompatible changes to `stable` packages against `### Breaking` entries ([API stability](https://github.com/nsgo-dev/nsgo/blob/main/docs/architecture/api-stability.md)). A pure rename or move instead keeps the old name for one minor release as a forwarding declaration marked `//go:fix inline` and `Deprecated:`, listed under `### Deprecated` ([renames and moves](https://github.com/nsgo-dev/nsgo/blob/main/docs/architecture/api-stability.md#renames-and-moves)).
