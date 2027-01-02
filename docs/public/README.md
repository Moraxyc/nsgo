# Public docs

The guides the website publishes at <https://nsgo.dev/docs/>,
for people building apps with NSGo, then for authors of components and
people working on NSGo. They read as they are on
GitHub; [nsgo-website](https://github.com/nsgo-dev/nsgo-website) builds them into
the site.

- Each language's folder mirrors `en/` path for path. A page missing in a
  language shows the English one there, with a notice.
- Front matter gives each page its `title`, an optional `description`, its sidebar `group`, in the page's language, and its `order` in the sidebar. Pages without a group, the introduction and the comparison, come first. The groups follow a reader's way in: Get started (the setup in `getting-started.md`, then the examples in `tutorials/`), Core concepts, Components (`ui/`), Toolchain, Platform features (`services.md`, the pages it was split into, such as `files.md` and `windows.md`, then `notifications.md` to `permissions.md`), Build and release (`building/`, `web.md` and `embedding.md`), Writing components (`authoring/`) and Contributing (`contributing/`). A long page splits into pages of one subject each, as `building/` does, rather than growing past a few hundred lines.
- A page reads from the common case to the rare one, as [Docs and the website](en/contributing/docs.md#writing-a-page) says.
- `index.md` is the docs' first page. Link between pages with relative
  `.md` links (`[Testing](testing.md#run-on-a-platform)`); the site rewrites
  them.
- The layout shows the title and description, so a page's body starts at
  `##`.
- A Go block runs above itself on the site when its info string marks
  it: `` ```go preview=button/basic `` shows that demo of
  `examples/previews`, which holds the block's code with what it leaves
  out, and `` ```go program `` builds the block as a whole `app.go`, whose
  `main` the site skips to run its `Root`.
  `height=240` sets the box's height in pixels. GitHub ignores the marks.
  Both languages mark the same blocks; a demo shows Chinese words on
  Chinese pages, and `examples/previews`' tests fail on a mark naming no
  demo.

The site also serves the English pages as Markdown for language models, at `/llms.txt`, `/llms-full.txt` and `/docs/<page>.md`, and `skills/nsgo/` tells agents the same for apps: keep it current with these pages ([Docs and the website](en/contributing/docs.md#for-agents)).

How the engine works, and why, is in [ARCHITECTURE.md](../../ARCHITECTURE.md),
`docs/architecture/`, and `docs/decisions/`, which stay internal.
