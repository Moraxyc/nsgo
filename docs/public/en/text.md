---
title: Text
description: Show text with spans, fonts, selection and documents.
group: Core concepts
order: 23
---

## A text

`core.Text` is one paragraph, laid out by the platform's text engine. It wraps inside its box. A text whose box takes its width from its content, such as an absolutely positioned label, stays as wide as its longest word, as CSS's fit-content does.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` is fixed; `ContentFunc` follows signals.
- `WritingMode` sets `core.WritingModeVerticalRL` for vertical Chinese and Japanese text (default `core.WritingModeHorizontal`). It applies only to that `core.Text` and is not inherited by child views. Lines run top to bottom and columns stack right to left; CJK characters and vertical punctuation stay upright with vertical glyph forms (`vert`), while Latin runs rotate 90° clockwise. A fixed height wraps into columns to the left, and `MaxLines` and `EllipsizeMode` apply per column. Supported on macOS, iOS, tvOS, watchOS, Windows, Linux, Android and the web (display text only; inputs remain horizontal).
- `MaxLines` limits lines, and `EllipsizeMode` places the "…".
- `Style.LineBreak` chooses where lines break. `core.LineBreakSpaces` breaks at white space only, so a command such as `git status --short` never leaves `--` at a line's end, and inside a word only when the word alone is wider than the line. `core.LineBreakAnywhere` breaks between any two characters, for hashes and long tokens. By default lines break as the platform breaks them in the text's language, and `core.LineBreakAuto` goes back to that under a view that sets another. It applies to a whole text, so spans that set it are ignored, as it is in inputs. Copies and screen readers get the text unchanged.
- `AdjustsFontSizeToFit` shrinks text to fit, down to `MinimumFontScale`.
- `cx.SetFontScale(1.25)` scales text across the app, overriding the host or system multiplier. `cx.SetFontScale(0)` follows the latest setting again. `cx.Env().FontScale()` reports the effective multiplier. `cx.Env().SystemFontScale()` reports the host's or system's whatever the app sets, so an app's own text size setting can multiply it: `cx.Effect(func() { cx.SetFontScale(cx.Env().SystemFontScale() * size.Get()) })`. Views that disable font scaling keep their authored size.
- Text inherits `FontSize`, `Color`, `LineHeight` and other text fields from the views around it, as in CSS.

## Runs and links

`Spans` builds a text from runs, each with its own style. A span with `OnPress` is a link.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- Set a span's `VerticalAlign` to `core.VerticalAlignSub` or `core.VerticalAlignSuper` (`align-sub`, `align-super`) for subscripts and superscripts. Set its font size separately. For an exact position use `BaselineShift: core.Pt(3)` to raise it three points or `core.Pct(-20)` to lower it by a fifth of its line height.
- Horizontal `Padding` on a text span stays with its text as it wraps. Native underlines clear the descenders of each run's font in a mixed-font line unless you set `TextUnderlineOffset`, and keep the underline of a line cut by `MaxLines` with `EllipsizeClip` whole. Set `TextDecorationStyle: core.DecorationZigzag` (or class `decoration-zigzag`) for crisp 45° diagnostic underlines; explicit sub-1pt `TextDecorationThickness` values (such as `core.Pt(0.7)`) are preserved on HiDPI displays.
- `SpansFunc` rebuilds spans as signals change, updating only what differs.
- A span's `Background` and `CornerRadius` draw a box behind its words.
- A span's `Style.Hover`, `OnMouseEnter`, `OnMouseLeave` and `Tooltip` follow the mouse on its words, as one run across the lines it wraps onto.
- A span's `OnContextMenu` (or `Text.OnContextMenu` for the whole paragraph) handles secondary clicks on those words without swallowing enclosing context menus on surrounding text.
- `Attachment` puts a view, such as an icon or chip, inside the line. It lays out in the text's width, as a CSS `inline-block` does: the span's percentage `Width` is of that width, and wider content wraps in it. Set `Style.VerticalAlign` (or `align-baseline`, `align-text-top`, `align-text-bottom`, `align-middle`, `align-center`) to position it against the surrounding font; `core.VerticalAlignCenter` centers fixed-height chips on the font's ascent/descent box rather than CSS `middle`'s x-height midpoint:

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## Fonts

`FontFamily` takes a family or a CSS-style list, each family covering characters the earlier ones lack. `core.FontMonospace` is the system's fixed-pitch font. `FontAxes` and `FontFeatures` set variable axes and OpenType features.

Ship fonts under `resources/` and register them at start, or register bytes later:

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, collection, WOFF 1.0 or WOFF2
```

Use the returned names in `Style.FontFamily`. NSGo reads them from the font, not its filename. WOFF2 takes a single face, not a collection. The compressed font stream, decompressed tables and reconstructed font are each limited to 64 MiB. An invalid stream returns an error without replacing registered faces. On the web, text refreshes when the browser finishes loading the face.

`Language` sets a text's language, which picks regional character forms, such as Japanese kanji:

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

Text follows the user's text size unless `NoFontScaling` is set; `MaxFontSizeMultiplier` caps it.

`FontSmoothing: core.FontSmoothingAntialiased`, or the `antialiased` class, draws lighter grayscale-antialiased glyphs on macOS (including text inputs) and the web, as CSS's `-webkit-font-smoothing: antialiased`; text and inputs inherit it, and `FontSmoothingAuto` (`subpixel-antialiased`) restores the platform's rendering.

## Selection

`SelectableOn` lets the user select and copy a text. A `View` with `Selectable` selects its texts together, like a web page. `OnTextSelection` reports the selection as text, Markdown and HTML, with `Bounds`, the box of its lines, and `FocusBounds`, the caret where the user's drag ended, both in the view: move them into the surface with the view's `Ref.Bounds` to anchor an `Overlay` beside the selection. Its `Ranges` hold each text's `Ref` and the UTF-16 offsets selected in it. HarmonyOS and the terminal report no selection. `cx.ClearTextSelection` clears any active selectable-text highlight and cancels a selection drag in progress.

On iOS, iPadOS, Android and macOS, `SelectionActions` adds the app's own items, each a `Name` and a `Label`, to the system's selection menu: after Copy and Select All in the edit menu or Android's toolbar, and at the end of macOS's secondary-click menu. `OnSelectionAction` receives the chosen item's `Name`; the selection it acts on is the one `OnTextSelection` last reported. `SelectionActionsFunc` changes the items with the app's state, and `nsgotest`'s `App.SelectionAction` chooses one in a test. Other targets show no such menu, so offer the same actions there another way, such as an `Overlay` beside the selection.

A double click or a long press selects a word. On macOS and iOS words come from the system's dictionary, which splits Chinese and Japanese into words; elsewhere they follow Unicode's word boundaries. `cx.WordRange` and `cx.NextWord` give the same words for an app's own text handling, in UTF-16 offsets.

`cx.MeasureText` measures a string in a font.

## Documents

`base/textview` shows Markdown or HTML: headings, lists, tables, code, images, formulas and links.

```go
textview.TextView{
	Markdown: "## NSGo\n\nNative views from **Go**.",
	Styles:   ui.TextViewStyles(cx),
	OnLinkPress: func(e textview.LinkPressEvent) {
		if core.CheckLinkURL(e.URL) == nil {
			cx.OpenURL(e.URL, nil)
		}
	},
}
```

`e.Modifiers` holds the keys held with the press, so a Command-click can go to the browser while a plain click stays in the app. Resting the pointer on a link shows where it goes in the `LinkHint` the view draws, which `ui.TextView` sets. A secondary click on a link, or on an image in one, opens a menu with Open Link and Copy Link: the platform's on macOS, Windows, Linux, Android and iOS, where a long press opens it too, and on the web one drawn over the page. `LinkMenu` gets the link's URL and those items and returns the menu, adding the app's own items or `nil` to leave the click to the platform. A blank URL has no menu.

- **Formulas and diagrams**: add [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich) (`rich.Plugins()` for both, or `nsgo-rich/formula` / `nsgo-rich/diagram` individually for link isolation) to `Plugins` to draw TeX and Mermaid. Any `textview.Plugin` can draw a code language; set `SelectableDrawing: true` on a code plugin to mount its drawing directly inside `PartDrawingScroll` so selectable texts inside it participate natively in a selectable `TextView`.
- **Streaming**: `Options.Streaming` shows a document arriving in pieces, such as a chat reply, without flashing half-written Markdown, while `TextView` parses growing `MarkdownFunc` inputs incrementally (checkpointing settled blocks, fenced code and pipe tables). Apps that transform a streaming `Document` before passing it to `TextView` can use `textview.NewMarkdownStream(opts, extensions...)` and call `stream.Update(source)` on each chunk. `FadeIn` fades new characters in. Set `RenderCustomLive` to update custom blocks in place from a reactive `live func() textview.Custom` getter instead of remounting on every change (returning `nil` falls back to `RenderCustom`).
- **Spans, images and spoilers**: HTML `<span>` and `<font>` elements that ask for a color or carry `data-*` attributes read as `textview.Span` with their colors and `Attributes`, and `<img>` elements keep their `data-*` attributes in `textview.Image.Attributes`, so an app maps its own markup onto them; `textview.Spoiler` hides its content behind a bar in `PartSpoiler` until pressed, `TextView.SpoilerTooltip` states why, and attachments inside a hidden spoiler take no presses.
- **Code blocks**: `CodeBlockMaxLines` caps each code block at that many lines and scrolls the rest vertically inside a fixed height, computed from the code's line height and `PartCodeBlockScroll`'s vertical padding before layout so the block never resizes; without a code line height the blocks are not capped.
- **Headings**: `textview.NewHeadings` given to `TextView.Headings` lists the document's headings for an outline, and scrolls to one by its anchor from the outline or a link in the document, however far away it is. `Ref` finds the view of a heading near the viewport:

```go
headings := textview.NewHeadings(cx)
textview.TextView{
	Markdown: guide,
	Headings: headings,
	OnLinkPress: func(e textview.LinkPressEvent) {
		if anchor, ok := strings.CutPrefix(e.URL, "#"); ok {
			headings.Reveal(anchor, core.RevealOptions{Vertical: core.ScrollAlignStart})
		}
	},
}
```

- **Search**: a `textview.Search` finds and highlights text across views:

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## Rich text editing

On macOS, iOS, Windows, Linux (GTK 4.14 and later), Android and the web a screen reader reads the rich editor's and the code editor's full text and selection, including mentions as displayed, and on all but the web finds any range where it shows. An editor built around a hidden `core.Input` can supply its own `AccessibilityDocument` where `Env.ReadsAccessibilityDocuments` says one is read: the selection in UTF-16 units, `Value`, the part of the text the input's own value stands for (one for one when as long, as a window of lines around the caret is, else replaced by it, as an empty value replaces a selection), and `Runs` placing each part of the text on the `core.Text` (by its `Ref`) that shows it. The web shows the document in the field itself, so edits outside `Value` are undone. Masked inputs ignore the override.

`ui/richeditor.View` edits rich text with the theme's look; `base/richeditor` has the unstyled form. On phones, a long press selects and the system's edit menu offers Copy, Cut and Paste. On macOS, Windows and Linux a right click opens the same edit menu at the pointer, keeping a selection it falls inside; a `base.ContextMenu` around the editor opens its own menu instead. Set `AutoCapitalize` (such as `core.AutoCapitalizeNone` for literal or source text) and `NoAutoCorrect` on `View` to control the editor's hidden input; their zero values match `core.Input`.

`richeditor.Toolbar` holds buttons that follow the editor: each shows whether its mark or node is active, is disabled while its command cannot apply, and gives the keyboard back after a press. Put `ToolbarButton`s in it with `ui.ToolbarGroup`, `ui.ToolbarSeparator` and controls of your own. In `View.BubbleMenu`, which shows over a selection while it returns content, the same buttons follow that view and need no `Editor`:

```go
marks := ui.ToolbarGroup{Children: []core.Node{
	richeditor.ToolbarButton{Icon: lucide.Bold, Label: "Bold", Command: "toggleBold", Active: "bold"},
	richeditor.ToolbarButton{Icon: lucide.Italic, Label: "Italic", Command: "toggleItalic", Active: "italic"},
}}
return core.VStack(core.Style{Gap: 8},
	richeditor.Toolbar{Editor: session, Label: "Formatting", Children: []core.Node{marks}},
	richeditor.View{Editor: session, BubbleMenu: func() core.Node {
		if !selected.Get() {
			return nil
		}
		return richeditor.Toolbar{Label: "Formatting", Children: []core.Node{marks}}
	}},
)
```

`Run` takes a `Command` of your own and `ActiveFunc` a condition of your own. `Style` on the bar and its buttons merges over the theme's look, and `Draw` on `base/richeditor`'s `ToolbarButton` puts any control on the same behavior. The bubble menu stands above the selection unless `BubbleMenuPlacement` says otherwise, 4 points off it where `BubbleMenuOffset` is 0 (`base/richeditor` leaves no gap). `Styles.BubbleMenu` styles its surface and `Styles.BubbleMenuEnding` what its `Transition` goes to as it leaves, `Styles.TaskCheckbox` a task's box, whose `Selected` state is checked, and `View.TaskCheckbox` draws the mark in it.

Copy and Cut write the selection's text and HTML, so formatting survives a paste into another app, and marks, mentions and an app's own nodes one into another rich editor. Links to `javascript:`, `vbscript:` and `data:` addresses are read from HTML and Markdown as plain text, and written to neither. Set `ClipboardTextSerializer` on a `base/richeditor` plugin to choose the plain text for Copy and Cut. For a source editor that stores each line in a paragraph, return `slice.Content.TextBetween(0, slice.Content.Size, "\n", "")` to preserve line breaks and blank lines.

A `Mention` or `Suggestion` tells the app what is being typed through `SuggestionStateOf`; the app shows the list and moves through it in `SuggestionOptions.OnKey`, returning true for each key it takes. Return false when nothing matches, so that Enter starts a new line:

```go
richeditor.Mention(richeditor.MentionOptions{Suggestion: richeditor.SuggestionOptions{
	OnKey: func(key string) bool { return list.Len() > 0 && list.Press(key) },
}})
```

`Session.CoordsAtPos(pos, side)` answers where a caret at a position is, and `PageCoordsAtPos` the same in the window, for what the app places by the text: where a line wraps at the position, a `side` below 0 is the end of the line before and otherwise the start of the line after. Neither has an answer for text a closed fold hides. Resting the pointer on a link shows where it goes; an app with a link card of its own returns nil from `View.LinkHint` to show none.

Set `BlockHandle: richeditor.BlockHandle` on `ui/richeditor.View` for a handle in the margin beside the block holding the selection. Dragging it moves that block, or all the blocks a selection covers, to the line that shows where they land, as one undo step; Escape, or letting go where no line shows, leaves the document as it was. Touch screens have little margin to grab, so set it where `cx.Env().Desktop()` is true. `Styles.BlockHandle`, `DragPreview`, `DragSource` and `DropCursor` style its parts. For a handle of your own, call the session's `DragBlock`, `DragTo`, `EndDrag` and `CancelDrag` from its `Responder`.

`richeditor.ParseMarkdown` and `WriteMarkdown` read and write a document as GitHub Flavored Markdown. What is written reads back as the same document, in other Markdown parsers too, with text escaped only where it would read as markup: `file_name` stays as typed. Markdown has no syntax for empty paragraphs, text alignment, or marks such as underline and highlight, so store the document as JSON (`DocJSONString`) when those matter. To copy a selection as Markdown, return `richeditor.WriteMarkdown(schema.TopNode.Create(nil, slice.Content, nil))` from `ClipboardTextSerializer`.

For find and replace, add `richeditor.Search(richeditor.SearchOptions{MatchClass: "bg-amber-300/50", ActiveMatchClass: "bg-amber-400"})` to `SessionConfig.Extensions` with the other extensions. `SearchOptions` also takes `InitialQuery` and `InitialRange` to start with a query and range. The classes highlight matches without changing the document; an empty `ActiveMatchClass` uses `MatchClass`, and an empty class draws nothing. Matches cross formatting changes but stop at inline objects and paragraph boundaries.

```go
q := richeditor.SearchQuery{Text: "cedar", Replace: "pine", WholeWord: true}
editor.Dispatch(richeditor.SetSearchState(editor.State().Tr(), q, nil))
editor.Run(richeditor.FindNext)
```

`FindNext` and `FindPrev` wrap, and the `NoWrap` forms stop at the ends. `ReplaceNext` replaces the selected match and selects the next one, or selects the next match when none is selected; `ReplaceNextNoWrap` does not wrap. `ReplaceCurrent` replaces an exactly selected match and keeps its replacement selected. `ReplaceAll` takes one undo step. Run the same commands by name with `Session.RunNamed`: `setSearchState` takes a `query` (a `SearchQuery` or an object with `search`, `replace`, `caseSensitive`, `wholeWord`, `regexp` and `literal`) and an optional `range` (a `SearchRange`, a pointer to one, or an object with `from` and `to`), beside `findNext`, `findNextNoWrap`, `findPrev`, `findPrevNoWrap`, `replaceNext`, `replaceNextNoWrap`, `replaceCurrent` and `replaceAll`. Pass a `*richeditor.SearchRange` instead of `nil` to search part of the document. An empty query clears the highlights. Search ignores case unless `CaseSensitive` is set. Unless `Literal` is set, `\n`, `\r`, `\t` and `\\` in a plain query and in `Replace` are those characters. A plain query reads `\r\n` and `\r` as `\n`. With `Regexp`, Go's regular expression syntax applies. `Replace` expands `$&` (the match) and `$$` always; only `$1`..`$9` take capture groups with `Regexp`, not Go's `${name}` or `$10`. Read `Matches` and `Err` from `richeditor.SearchStateOf(editor.State())`, and call `q.Err()` or `q.Valid()` on a query.

Add `richeditor.Details()` for blocks that fold away behind a summary line, which read and write as HTML's `<details>` in HTML and Markdown. The `open` attribute, true by default, is how a fold is first drawn. From then on a press on its marker opens and closes it, in a read-only editor too, without changing the document or its undo history. Finding text in a closed fold opens it. Insert one as any node:

```go
fold := editor.State().Schema.Nodes["details"].CreateAndFill(nil, nil, nil)
editor.Dispatch(editor.State().Tr().ReplaceSelectionWith(fold, false))
```

`Styles.Nodes` styles its parts, `details`, `detailsSummary` and `detailsContent`, `Styles.DetailsMarker` the marker's button, and `View.DetailsMarker` draws what the button shows.

Without a height the editor is as tall as its document and grows and shrinks with it. `MaxHeight` stops it there and scrolls the document inside, and `MinHeight` keeps it at least that tall, so a message composer is an editor with a `MaxHeight`:

```go
richeditor.View{Editor: session, Placeholder: "Message", Style: core.Style{MaxHeight: core.Pt(120)}}
```

A `Height` or `FlexGrow` gives it a fixed box that the document scrolls in. Typing and moving the caret keep the caret in view, in the scroll views around the editor too, and so does the box getting shorter, as when the software keyboard opens, unless the user scrolled away from the caret.

- **Scrolling**: `OnScroll` reports the offset as a `core.Scroll`'s does, and `OnContentSizeChange` the laid-out document's size without the `Content` part's padding. `Ref.ScrollOffset` reads the offset and `Ref.ScrollTo(at, animated)` sets it, to restore a reading position.
- **Revealing**: `Ref.RevealPosition(pos, align, animated)` scrolls a document position to the start, center or end of the editor and of the scroll views around it, or the least that shows it with `core.ScrollAlignNearest`, once layout settles. It opens the folds around the position and leaves the selection, focus, undo history and an active composition alone. `ScrollMargin` keeps what it and the selection reveal that far clear of the editor's top and bottom, such as below a header floating over it.
- **Files**: `OnPasteFiles` receives pasted files and images, and `OnFileDrop`, `OnFileDragEnter` and `OnFileDragLeave` files dropped on the editor, as a `core.View`'s do. The editor inserts nothing for them.
- **Tables**: `OnTableMenu` receives the table, row or column and box of a grip pressed without a drag, to open a menu there. `TableOptions.FullWidth` keeps a table as wide as the text around it after every column is resized.
- **Keyboard bar**: `InputAccessoryViewID` names the `core.InputAccessoryView` shown above iOS's keyboard while the editor has the focus.

For a custom text control, `Ref.OpenEditMenu` opens the system's edit menu over a focused `core.Input`, `Ref.ShowTextLoupe` and `Ref.HideTextLoupe` drive the native text selection magnifier (`UITextLoupeSession` on iOS 17+, `Magnifier` on Android) while dragging selection handles, `Input.OnTextCommand` intercepts platform field editing commands across all Tier 1 targets (AppKit key bindings and `~/Library/KeyBindings` on macOS, hardware-keyboard Emacs chords on iOS, GTK 4 `GtkText`/`GtkTextView` action signals on Linux, standard Win32/RichEdit field keys on Windows, hardware-keyboard `EditText` keys on Android, and browser field keys plus cancelable `beforeinput` deletions on the web—never while composing), and `Input.OnCaretDrag` receives `core.CaretDrag` offsets from a software keyboard's trackpad gesture (such as iOS's spacebar drag).

## Code editing

`ui/editor.Editor` edits code in the theme's look (`base/editor.Editor` is the unstyled form) with syntax highlighting, folding, search, diagnostics and decorations.

A completion item with `Snippet: true` inserts its `InsertText` as an LSP snippet, as `insertTextFormat` 2 asks, such as `func ${1:name}(${2}) {\n\t$0\n}`: its first placeholder is selected, Tab and Shift+Tab move between them, and reaching `$0`, or moving the caret out of the snippet, gives Tab back to indenting. `OnScroll` reports the editor's scroll offset, content size and viewport, as a `core.Scroll`'s does, for a separator or a fade where the text scrolls under an edge.

Tab and Shift+Tab indent, so to leave the editor with the keyboard press Ctrl+M first, or Ctrl+Shift+M on Apple platforms: Tab and Shift+Tab then move the focus until it is pressed again. Tell your users so where the editor first shows, as [WCAG 2.1.2](https://www.w3.org/WAI/WCAG22/Understanding/no-keyboard-trap.html) asks, or run `editor.ToggleTabMovesFocus` from a menu or a button of yours. In a `ReadOnly` editor Tab and Shift+Tab always move the focus.

For custom syntax color schemes or font styles (bold, italic, underline) on large files without copying the whole document, set `LineSpans` to return `[]editor.StyledSpan` (byte offsets in the line's text) synchronously for each mounted line. Set `NoHighlighting: true` when `LineSpans` replaces built-in highlighting while keeping `Language` rules (comments, brackets and indentation). Spans merge over built-in highlighting and under `Decorations` and `Diagnostics`, and signals read inside `LineSpans` update only the mounted rows when they change.
