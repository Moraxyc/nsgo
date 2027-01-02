---
title: Extensions and plugins
description: Add commands to nsgo, join its builds with plugins, and run the nsgo a module pins.
group: Toolchain
order: 60
---

This page covers the `nsgo` command line. For plugins an app loads at runtime, see [signed TSX packages](https://github.com/nsgo-dev/nsgo-tsx/blob/main/docs/public/en/packages.md) for functions and views or [native extensions](native-extensions.md) for trusted desktop libraries.

## Extensions

`nsgo X` runs an extension when `X` is not a built-in command, as git and cargo do:

1. A tool named `X` or `nsgo-X` in the module's `go.mod`, at the version it requires.
2. Otherwise an `nsgo-X` program on `PATH`.

A library ships one as a Go main package named after the command. Apps add it with `go get -tool example.com/maps/cmd/maps@latest`, then run `nsgo maps`. `nsgo help` lists the extensions it finds.

## Plugins

A plugin joins `nsgo build`, `dev`, `check` and `test`: it can add files to builds, reload its own files and add checks and tests. [NSGo TSX](https://github.com/nsgo-dev/nsgo-tsx) is one. Add it to the module and enable it in `nsgo.yaml`:

```sh
go get -tool github.com/nsgo-dev/nsgo-tsx/cmd/nsgo-tsx
```

```yaml
plugins:
  github.com/nsgo-dev/nsgo-tsx/cmd/nsgo-tsx:
    limits: default
```

`-plugin tsx.limits=default` sets a setting for one run. Write a plugin with package `toolplugin`, whose `Handle` answers `nsgo`'s JSON requests.

Under `nsgo dev`, a plugin reloads the files whose extensions it names in `Response.Watch` without a Go build. These are the files the app embeds, and those in the directories it names in `Response.WatchDirs`, absolute or relative to the app's directory. Those directories are watched recursively, except for `.nsgo`, `node_modules` and the paths in `dev.ignore`.

## The module's nsgo

`go.mod` pins the project's NSGo. Inside the project, an installed `nsgo` of another version runs the pinned one, so everyone builds alike. `nsgo version` says which ran. `NSGO_NO_DELEGATE=1` runs the installed one instead.
