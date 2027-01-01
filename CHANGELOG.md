# Changelog

## [0.8.0] - 2026-12-28

NSGo 0.8.0 unifies semantic theme colors into `core.Color`, adds three-column `SplitView` navigation, rich-editor toolbars and whole-document screen-reader support, compressed/CUDA GPU textures, and pure-Go DMG packaging, and includes breaking API changes listed below.

### Highlights

- **Semantic theme colors.** Widen `core.Color` to `uint64` carrying theme tokens, `currentColor`, and `color-mix()` on `Style` and `Canvas`, with `geometry` value types and `HStack`/`VStack`/`ZStack`. (#5162, #5164, #5190, #5242 by @oneo-me)
- **SplitView and rich-editor UX.** Add three-column `SplitView` (Liquid Glass on iOS), `richeditor` toolbars, `Details`, and block drag handles, and read whole documents to screen readers. (#4813, #5030, #5041, #5250, #5293, #5810, #5812 by @oneo-me)
- **GPU compute, compressed/CUDA textures, and present modes.** Add `gpu.NewComputeRenderer`, BC/BC6H/ETC2/ASTC/KTX2 and `ExternalCUDA` textures, `gpu.Waker`, and mailbox/immediate present. (#2296, #5405, #5487, #5636, #5910, #5918, #6018 by @oneo-me, @houko)
- **Pure-Go DMG, SVG icons, delta patches, and `nsgo serve`.** Build mountless macOS DMGs and `icon.svg` assets in Go, package external builds, serve web builds, and ship binary update patches. (#4936, #5055, #5275, #5319, #5669 by @oneo-me, @Moraxyc)

### Breaking

- Widen `core.Color` to `uint64`, require `Scope.ResolveColor` on tokens, and unify `CurrentColor` and `ParseColor`. (#5162, #5164, #5242 by @oneo-me)
- Remove `DeferredColor`, `DeferredColors`, `DeferredEdgeColors`, `ColorValue`, `ParseColorValue`, and `PaintDeferred`. (#5242 by @oneo-me)
- Remove `Style.Box`, `ui.HStack`, `ui.Spacer`, `ui.Text*`, `ui.Tabular`, `ui.Icon*`, and `ui.Colored`/`Filled`/`Fixed`. (#5162, #5164, #5242 by @oneo-me)
- Drop `*core.Scope` from `ui.FocusRing` and `ui.Hovered`, and make `ui.CardStyle` a `core.Style` value. (#5242 by @oneo-me)
- Pass `core.PressEvent` with held modifier keys to `ui.Link.OnPress`. (#4932)
- Replace `core.View.WheelNotchesOnly` with `core.View.WheelActivation` and return `bool` from `core.View.OnWheel`.
- Show a view's own style during keyframe `Delay` and after the final iteration on every backend by default. (#5377 by @houko)
- Report the active keyboard layout's own letter in `KeyEvent.Key` on Windows and the web too, such as Cyrillic. (#5867 by @oneo-me)
- Count `base.Carousel` slides in tree order when the track runs right to left, matching `Index` and `OnChange`. (#5356 by @oneo-me)
- Replace `AccessibilityDocument.SelectionBounds` with `Runs`, placing text on the `core.Text` showing it. (#4813)
- Take only an expression in `core.Ref.Evaluate`, wrapping statement blocks as `(() => { ... })()`. (#5694 by @houko)
- Editor: Offer Escape to a `richeditor` plugin only when `TakesEscape` is true, and return `Search` as an `Extension`. (#4857, #6196 by @oneo-me, @carvalab)
- Editor: Pass `ScrollAlignment` and `animate` to `richeditor.Ref.RevealPosition`, and a break side to `CoordsAtPos`. (#5639, #5640, #5641 by @oneo-me)
- Editor: Remove `CaptureKeys`, `LastKey`, and `KeyCount` from rich-editor suggestions in favor of `OnKey`. (#5639, #5641 by @oneo-me)
- GPU: Keep `NewHardwareRenderer` for drawing, move Vulkan compute to `NewComputeRenderer`, and own `WriteTexture` bytes. (#4870, #5487 by @oneo-me)
- CLI: Leave non-store macOS packages unsigned without `-sign` or `sign.identity` (pass `-sign -` for ad hoc). (#5669, #5670 by @oneo-me)
- nsgotest: Embed `PointerState` on `Event`, use `[]HeaderSymbol` on `ScreenConfig`, and use `DrawingRenderer`. (#5028, #5385, #5446, #5447 by @oneo-me)
- nsgotest: Remove `App.ScrollHandle` and require `PopupMaterials` explicitly for material popups on macOS. (#5207)
- GPU: Refuse WGSL operators that need parentheses, such as `a && b || c`, as browsers do. (#6799, #6802 by @oneo-me)
- GPU: Report copies between textures of different sample counts, or past their bounds, instead of clipping them. (#6699 by @oneo-me)
- CLI: Reject `apple.info` keys NSGo writes itself, naming the setting to use instead. (#6394 by @oneo-me)
- nsgotest: Limit `NoGPUCompute` to what WebGL 2 and GLES 3.0 share, with `EditGPUFeatures` to turn features on. (#5340 by @oneo-me)

### Added

- Core: Add `NewLinkedSignal`, `Scope.Carry`, `FocusOnTyping`, `WatchBounds`, `WatchDirection`, and `AppDirs`. (#4865, #5182, #5211, #5220, #5356, #5515, #6252, #6476 by @oneo-me, @houko)
- Core: Add stylus `PointerState`, `View.OnAuxClick`, `TouchPassive`, `CancelPress`, and YAML action keymaps. (#5028, #5032, #5144, #5265, #5766 by @oneo-me)
- Core: Add `AccessOpen` confining, `ClipboardOptions.HTML`/`Done`, `SaveOptions` filters, and `Scope.PickMedia`. (#5082, #5168, #5639, #6386, #6387, #6398, #6411 by @oneo-me, @houko, @rxliuli)
- Core: Add `Native.Focusable`, `Input` context-menu actions and reactive `Func` props, and `Ref.CommitComposition`. (#4934, #5072, #5204, #5308, #5309, #5311 by @oneo-me)
- Core: Add `FadingEdge`, `ScrollbarInset`, `FlexContent`, and `List` `RevealIndex`, `OnPrefetch`, and `RetainNearbyRows`. (#5034, #5043, #5403, #5958 by @oneo-me, @houko, @XiaoMengXinX)
- Core: Add `RoleList`, `RoleListItem`, `RoleTabPanel`, `RoleTimer`, `AccessibilityCurrent`, and `ElementsHidden`. (#5113, #5165, #5383, #5408, #6300 by @houko)
- Core: Add `Drawing.SetDither`, `Path.Grow`/`Reset`, `NewDrawing`, `KeyframeAnimation.Fill`, and `LayoutAnimation.OnEnd`. (#5377, #5384, #5405, #5492, #5522, #5733, #6490 by @oneo-me, @houko)
- Styles: Add `@container` queries, `BackgroundClip`, `DecorationZigzag`, `TextIndent`, `ClipPath`, and `FontSmoothing`. (#5044, #5074, #5112, #5140, #5333, #5426 by @oneo-me, @Laotree, @henry-wm)
- Styles: Support theme tokens and `calc()`/`min()`/`max()`/`clamp()` in classes, `cubic-bezier`, and `transition-[...]`. (#5198, #5199, #5201, #5331 by @oneo-me, @QuentinHsu)
- Desktop: Add `desktop.SetAppIcon`, `PanelOptions.Floating`, `WindowLevelScreenSaver`, and Linux primary selection. (#4900, #4984, #5084, #5158)
- Mobile: Add iOS `HoldBackgroundTime`, `OnFileDrop`, `UITextLoupeSession`, `HeaderSymbol.Badge`, and header scroll fade. (#5169, #5446, #5762, #5877, #6296 by @oneo-me, @rxliuli)
- Mobile: Add Android fast-follow asset packs, `allow_backup`, `min_sdk`, `screen_orientation`, and `SharedItem.Subject`. (#5002, #5003, #5106, #5345, #5762 by @oneo-me)
- Media: Add `CanPlayMedia`, `MediaDecoders`, `screencapture.PickStream` audio, Linux MPRIS 2, and web Media Session. (#5527, #5528 by @oneo-me, @Moraxyc)
- Media: Add `audio.MonoOutput`, `PlayerOptions.LoopEnd`, and `Voice` `Offset`, `LoopStart`/`LoopEnd`, and `FadeIn`. (#5222, #5234, #5249, #5374, #5376, #5516, #5913 by @houko, @Laotree)
- Components: Add `MenuButton`, `Sheet` `Detents`/`Grabber`, `AlertConfig.Input`, `Dialog.Busy`, and `NoCloseOnEscape`. (#5005, #5012, #5067, #5069, #5393, #5969, #6032 by @oneo-me, @houko)
- Components: Add `DataTable` cell range selection/copy, `dock.Area.OnPanelDropOutside`, and divider double-click reset. (#4866, #5007, #5008, #5211 by @oneo-me)
- Components: Add `Composer` `ContinueLists`/`SubmitBehavior`/`EditorHeight`, `NumberInput.Live`, and alphanumeric OTP. (#5112, #5996, #6003, #6159, #6268, #6455 by @houko, @Laotree)
- Components: Add `Select` controlled search, `Combobox` `AutoFocus`/`NoFilter`/`Loading`, `OnDraftChange`, and `Row`. (#5067, #5207, #5970, #6144 by @oneo-me, @houko)
- Editor: Add snippet completions, SQL highlighting, `ToggleTabMovesFocus`, and `ReadOnlyFunc`/`SoftWrapFunc`. (#5053, #5213, #5950, #6246, #6270, #6402, #6417 by @houko, @iceyy-y)
- Editor: Add `DiffView` `Decorations`, `NoHighlighting`, `StatsOf`, and `IgnoreWhitespace`, and `TextView.Headings`. (#5209, #5400, #5401, #6309, #6471 by @oneo-me, @houko)
- RichEditor: Auto-grow up to `MaxHeight`, track scrolling, preserve link titles, and add regex escapes and `$&`/`$$`. (#4857, #5638, #5640 by @oneo-me, @carvalab)
- Terminal: Add Sixel and iTerm2 inline images, bundled themes, `MouseReportingBypass`, `SelectedText`, and TUI cells. (#4985, #5171, #5219, #5415, #6262, #6320 by @oneo-me)
- GPU: Add 3D and mip/layer storage textures, `@builtin(frag_depth)`, float/`RG11B10Float`, and `CheckPipelineLowering`. (#5097, #5317, #5339, #6023, #6027, #6050 by @houko)
- GPU: Add handle `Closed`/`OnClose` hooks, `SurfaceSampleCount`, `ViewDimension` checks, and indirect/step-rate flags. (#5259, #5334, #5461, #5908, #6258, #6259 by @houko)
- WebView: Add `AllowNavigation`, `OnDownloadStart`, `OnFullScreenChange`, `Inspectable`, and `RunInBackground`. (#5108, #5351, #5518, #5696, #5701, #5703, #6460 by @oneo-me, @houko)
- i18n: Add pure-Go CLDR `NewCollator`, `FormatUnit`, `FormatRelativeTime`, `FormatList`, and `FormatNumberWith` options. (#5193, #5194 by @oneo-me)
- Services: Add experimental Linux BlueZ (`ble`), Linux Secret portal, `gamepad.WithBackButtons`, and widget animations. (#5154, #5381, #5394, #5964 by @operaodev, @v-elves, @houko)
- Targets: Add HarmonyOS stylus/accent/transition/`ClipPath`, web `onPanic`/`onExit` and `web.mount`, and `build.cgo`. (#5079, #5087, #5132, #5193, #5221, #5316 by @oneo-me, @houko)
- CLI & Testing: Add `nsgo check -format json` and Tailwind checks, `-embed -slices`, and `LayoutTree`/`ViewPacing`. (#5165, #5433, #5903, #5915, #6110, #6462, #6543 by @houko, @iFwu)
- Core: Add `Window.Focused`, `Env.WindowFocused`, `DirectoryFromURL`, and `ClipboardOptions.Done` on more targets. (#5089, #6395, #6552, #6586 by @houko, @oneo-me)
- Core: Honor `KeyframeAnimation.FrameRate` natively and report `View.AccessibilityCurrent` on every target. (#5167, #5525, #6598, #6626 by @oneo-me)
- Desktop: Add app shortcuts to Dock menus, Jump Lists, and Linux launchers, and `WindowControls.Offset`. (#5086, #5544, #6594, #6628 by @oneo-me)
- Desktop: Blend Windows and Linux menu bars with the title bar, enable Edit items by the focused editor, and add Linux F11. (#5086, #5656, #6594, #6636 by @oneo-me)
- Linux: Blur behind popups through the compositor and authenticate users with polkit's dialog. (#5291, #6469, #6614 by @oneo-me, @houko)
- Mobile: Add `apple.devices`, hardware Tab and F1–F24 from a focused `Input`, and Android's file picker for web pages. (#5287, #5712, #6394, #6641 by @oneo-me)
- Mobile: Report a page's element full screen on Android through `WebView.OnFullScreenChange`. (#5707 by @oneo-me)
- Mobile: Tell iOS, tvOS, and Android hosts once when an embedded app has stopped. (#6657 by @houko)
- Components: Add reactive `*Func` twins across `base` and `ui`, and pull to refresh on `List` with `OnRefresh`. (#5749, #6516, #6635 by @oneo-me, @houko)
- Components: Add `ResizeHandleState` styling to `dock.Area` and `ResizablePanelGroup`. (#5628, #6631 by @everyx, @oneo-me)
- Components: Show `PopupMenu` and `MenuButton` menus on the web, and `TextView`'s link menu on iOS and the web. (#5292 by @oneo-me)
- Editor: Draw inline IME preedit text, clause underlines, and carets inside a composition. (#5607, #6627 by @oneo-me)
- GPU & Terminal: Support `FormatBGRA8UnormSRGB` on WebGL 2 and Kitty graphics feature queries. (#5325, #5592, #6632 by @oneo-me)
- Services: Add `systemproxy.ForRequest` and let `updater/component` fetch another app's signed installer. (#6468, #6533 by @houko)
- Targets: Add `harmonyos.orientation`/`min_sdk` and `web.brotli_quality`, and draw zigzag decorations on more targets. (#5347, #5431, #6624, #6629, #6650 by @oneo-me, @houko)
- nsgotest: Record haptics in `App.Haptics` and show the crashed thread of a simulator app that ends in a test. (#6741, #6753 by @houko, @oneo-me)
- nsgotest: Add `App.SetPickError`, `NSGO_TEST_TIMEOUT_SCALE`, and `nsgo test -target web -server`. (#5464, #5635, #6760, #6893, #6926 by @houko, @oneo-me)
- Editor: Add `OnLinePress` to `DiffView` for presses on a line's text by pointer, keyboard, or screen reader. (#5530)
- GPU: Add `NewSoftwareRendererFromConfig`, and hardware and compute renderers that can run on software adapters. (#5360, #5535 by @oneo-me)
- GPU: Add BC4, BC5, EAC R11/RG11, 16-bit unorm, and one- and two-channel half-float textures. (#5460, #5534)
- Android: Take files dragged in from other apps with `OnFileDrop`, and magnify text as selection handles move. (#5512, #6307 by @oneo-me)
- Components: Add a one-row look, `Variant: chat.ComposerInline`, and `MaxLines` to `chat.Composer`. (#6095 by @oneo-me)
- Accessibility: Tell screen readers a control's keys with `View.KeyShortcuts` and the `Shortcut` of `ui` controls. (#5828 by @oneo-me)
- Terminal: Add `Ref.Viewport` and `View.OnViewportChange` to align content with a terminal's rows. (#6284 by @oneo-me)
- Linux: Open a menu bar's menu with Alt and the first letter of its title. (#5953 by @oneo-me)
- Media: Read bundled files in parts with `Scope.OpenAsset`, a seekable reader for long media. (#5538 by @oneo-me)

### Changed

- Core: Cut view commit, text cache, Tailwind class merge, frame-move, and layout stats overhead, and add phase traces. (#5520, #5521, #6476 by @oneo-me)
- Core: Preserve native views and focused inputs across `Dynamic` reruns, append `storage.log`, and narrow `List` culling. (#4888, #4917, #4960, #5182, #5185, #5343, #5403 by @oneo-me, @XiaoMengXinX)
- Core: Keep renamed or moved public APIs for one minor release as deprecated `//go:fix inline` forwarders. (#4899)
- Components: Eliminate quadratic passes in large `RichEditor`, `Editor`, `TextView`, `Combobox`, `DiffView`, and `Plot`. (#5230, #5503, #5504 by @oneo-me)
- Media & Canvas: Support 12032×9024 bitmaps, zero-alloc `FillRect`/`StrokeRect`, shared rasters, and Java decodes. (#4883, #4896, #5047, #5825, #6006 by @oneo-me, @Moraxyc, @houko, @Laotree)
- Rendering: Unify border-over-child stacking, 8-space `Text` tabs, `SelectionColor` tinting, and stack transitions. (#5141, #5178, #5892, #5893, #5896, #6311 by @oneo-me)
- Apple: Keep iOS navigation bars fixed across pushes, morph iOS 26 Liquid Glass `MenuButton`s, and decode in sRGB/P3. (#4872, #5069, #5617, #5769, #5972 by @oneo-me)
- Android: Widen `TEXT_BATCH` stack packing, cut blur/frame/bitmap allocations, and use native system scroll indicators. (#4910, #4961, #4962, #5035, #5522, #6476 by @oneo-me, @XiaoMengXinX)
- Linux & Windows: Cut view memory ~45%, widen Linux text batches, nine-slice D2D shadows, and draw Win11 materials. (#4871, #4873, #5207, #5444, #5501, #6013, #6476 by @oneo-me)
- CLI: Narrow cross-target `nsgo check`, emit one-line `nsgo i18n` catalogs, and parallelize `nsgo test -target web`. (#5105, #5160, #5304, #5669, #6264 by @oneo-me, @OpenWaygate)
- Core: Reduce CPU time and allocations in commits, reactive updates, list sync, Tailwind, colors, and i18n. (#6532 by @houko)
- Components: Speed up streaming Markdown, search, editors, data tables, plots, flows, commit graphs, and large diffs. (#6512 by @houko)
- Terminal & GPU: Reuse `Mirror` render state, and speed up shader parsing and the software GPU device. (#5821, #5822, #6658 by @houko, @oneo-me)
- Android & Linux: Share a backdrop capture among nearby effects, and take no Android frames for hidden animations. (#5411 by @oneo-me)
- Rendering: Slide and cross-fade popped stack pages out over the page below outside iOS. (#5143, #6582 by @oneo-me)
- Web: Leave the WOFF decoder out of releases that never use it. (#6652 by @houko)
- Rendering: Reduce allocations in interaction looks, tooltip target scans, and streaming text fades. (#6805 by @houko)
- Web: Draw `DrawVertices` quads as native images, and raster only the visible part of a mesh. (#5829 by @oneo-me)
- Terminal: Scroll by pixels with touchpads, touch, and the scroll bar, which may rest between two rows. (#6563 by @oneo-me)
- Android: Package sound and video resources uncompressed in APKs, so players read them in place. (#5538 by @oneo-me)

### Deprecated

- GPU: Deprecate the `NewSoftwareRendererWith…` functions in favor of `NewSoftwareRendererFromConfig`. (#5535 by @oneo-me)

### Fixed

- Core: Fix `List` anchor/reorder drift, nested mounts, lazy `Each` reveal reflows, and spare-cell animation suspension. (#4881, #4958, #5468, #5469, #5483, #5956, #6111, #6221 by @oneo-me, @houko, @XiaoMengXinX, @rxliuli, @Laotree, @iFwu)
- Core: Fix responder bubbling, double-click modal dismissal, `Dynamic` hover/holder handoff, Tab order, and `OnError`. (#5387, #5836, #6108, #6359, #6376, #6486, #6492, #6530 by @oneo-me, @houko, @XiaoMengXinX, @J4ck1e2000, @iFwu)
- Layout & Styles: Fix intrinsic flex `MinWidth`, wrapping `MaxContent`, `AspectRatio` clamping, and `Fixed` insets. (#4941, #5201, #5391, #5392, #5957, #6031, #6335, #6405 by @oneo-me, @houko, @J4ck1e2000, @iceyy-y, @kvnloo, @751836594)
- Layout & Styles: Eliminate arm64 fused multiply-add color, gradient, raster, and keyframe drift relative to amd64. (#5297, #5914, #6021, #6079, #6163 by @houko)
- Accessibility & Input: Fix modal screen-reader isolation, non-Latin shortcuts, Tab stops, Escape, and read-only Return. (#5115, #5204, #5358, #5774, #5867, #5868, #5869, #5871, #6196, #6202, #6357, #6362 by @oneo-me, @houko)
- Components: Fix `DataTable` RTL, cell Tab stops, and column sizing, `DatePicker` presets, and `DockArea` compact drags. (#5211, #5341, #5398, #5862, #5998, #6010, #6160, #6244 by @oneo-me, @houko, @Laotree, @J4ck1e2000)
- Components: Fix `Slider`/`Carousel` RTL, popup focus restoration, disabled field fading, and `Dialog` tall scrolling. (#5207, #5356, #5626, #5627, #5761, #5771, #5881, #5949, #5958, #6011, #6064, #6242, #6243, #6361 by @oneo-me, @houko, @J4ck1e2000, @everyx)
- Editor: Fix CJK carets, 20k-line horizontal scrolling, `ReplaceAll` >10k matches, echo races, and iOS touch selection. (#5227, #5348, #5400, #5951, #6160, #6246, #6275, #6280, #6329 by @oneo-me, @houko, @rxliuli)
- RichEditor: Fix Select All commands, IME composition undo/replacement, RTL tables, bubble menus, and Markdown saves. (#4890, #5217, #5362, #5363, #5365, #5638, #5639, #5640, #5810, #5820, #6107, #6118 by @oneo-me, @J4ck1e2000, @iFwu, @751836594)
- TextView & Terminal: Fix CJK autolinks, padded-span selections, table floors, Sixel/Kitty seams, and TUI layout. (#4945, #4985, #5171, #5215, #5225, #5230, #5248, #5415, #6358, #6421 by @oneo-me, @houko, @everyx, @Diffumist)
- GPU: Prune non-fragment WGSL helpers, and fix WGSL handle helpers, built-in stages, AMD `insertBits`, and `select`. (#4891, #5335, #5532, #5629, #5650, #5651, #5912, #6049, #6053, #6066, #6151, #6476 by @oneo-me, @houko, @J4ck1e2000, @751836594)
- GPU: Fix D3D11 graphics storage, Metal discrete buffers, GL OOMs and upright textures, and software taps. (#5247, #5324, #5338, #5339, #5419, #5488, #5489, #5624, #5675, #5708, #5722, #6156 by @oneo-me, @houko, @Laotree)
- GPU: Fix frame fences, handle races, image texture conversions, draw index bases, and WebGL buffer copies. (#5986, #6015, #6017, #6020, #6045, #6214, #6258, #6260, #6292 by @houko, @J4ck1e2000)
- Media: Trim MP3 delays, fix WebP colors and VP8X sizes, and share frozen canvas pixel buffers. (#4875, #4926, #4939, #5024, #5110, #5276, #5647, #5906, #6042, #6059, #6147, #6148, #6314, #6348 by @oneo-me, @houko, @J4ck1e2000, @abdelrahmanwesamgad, @AtharvVhanalkar, @751836594)
- WebView: Support CSP-strict `Evaluate`, dialog/file prompts, pointer lock, hidden reloads, and Android `WebHTML` bridge. (#5694, #5695, #5697, #5698, #5699, #6476, #6477 by @oneo-me, @houko)
- Apple: Fix autorelease pools, CJK selection/breaks, synthetic italics, gradients, and full-screen hide. (#4980, #4999, #5264, #5272, #5332, #5364, #5389, #5423, #5471, #5486, #5498, #5531, #5622, #5646, #5891, #5894, #5905, #6456 by @oneo-me, @houko, @J4ck1e2000, @iFwu, @Laotree)
- Apple: Fix macOS 27 titlebars/trays/privacy, sub-image renders, input baselines, file drags, and trackpad swipes. (#5336, #5648, #5769, #5952, #5976, #6070, #6094, #6353, #6455, #6475 by @oneo-me, @houko, @J4ck1e2000, @rxliuli, @ayangweb, @abdelrahmanwesamgad, @monkeyWie)
- Apple: Fix iOS 26 header glass, expanded `SplitView` hangs, view filters, first-use `gpu.View`/haptics, and sheets. (#5301, #5446, #5688, #5972, #6106, #6130, #6133, #6154, #6155, #6287, #6390 by @oneo-me, @houko, @rxliuli)
- Android: Fix scroll/clip gates, pull-to-refresh, zoom/snap settling, and touchpad wheel/pinch. (#4878, #4885, #4909, #4946, #4947, #4956, #4957, #4983, #5102, #5245, #5671, #5884, #6124, #6198, #6199, #6339, #6347, #6450 by @oneo-me, @houko, @XiaoMengXinX, @J4ck1e2000, @XYenon)
- Android: Fix input selection/undo, modal keyboard focus, CJK text retries, picked-image OOMs, and 3D transitions. (#5021, #5457, #5482, #5672, #5762, #5778, #5859, #5896, #6025, #6026, #6311 by @oneo-me, @houko, @XiaoMengXinX)
- Linux: Fix Wayland activation and backdrop blur, GTK 4.14 glyph widths, Pango CJK baselines, and BlueZ cancel. (#764, #4913, #4929, #4994, #5229, #5310, #5451, #5490, #5491, #5584, #5718, #5850, #5990, #6029, #6067, #6470 by @oneo-me, @houko, @everyx, @operaodev)
- Linux: Fix IBus composition, input paste/focus events, popup placement, window sizing, alerts, and tray restarts. (#5772, #5773, #5848, #5849, #5853, #5857, #5861, #5863, #5865, #5866, #5872, #5875, #5878, #6013, #6037, #6363, #6385 by @oneo-me, @houko)
- Windows: Fix IME `FocusOnTyping`, ARM64 emoji/UIA, input scaling/drops, clipboard, and dark resize. (#4862, #4907, #4995, #5063, #5509, #5618, #5734, #5782, #5858, #5870, #5873, #5874, #5876, #6197, #6316, #6317, #6369, #6476 by @oneo-me, @houko, @Moraxyc, @iceyy-y, @NemoAlex)
- Windows: Fix nine-sliced D2D swap-chain retries, tray menus, MSIX/path validation, and busy-file reinstalls/uninstalls. (#5240, #5412, #5444, #6022, #6080, #6164 by @oneo-me, @houko, @ayangweb)
- Web: Fix Chromium image freeing, touch/scroll/hit-slop/IME handling, and tinted image caching. (#5223, #5273, #5372, #5388, #5439, #5764, #5765, #5766, #5767, #5880, #5882, #6182, #6298, #6334, #6337, #6422 by @oneo-me, @houko)
- Web: Fix modal stacking and entrance cancellation, accessible groups, and keyframe continuity. (#5407, #5768, #5854, #5855, #5856 by @oneo-me, @houko)
- HarmonyOS & MiniProgram: Fix ArkUI hit-testing, sticky headers, and scroll zoom, and mini-program/game touches. (#5883, #5898, #5899, #5900, #5901 by @oneo-me)
- Updater & CLI: Fix cross-process update locks, in-place macOS bundle swaps, icon fallback without Xcode, and CI runners. (#4856, #4940, #5118, #5189, #5367, #5463, #5704, #5961, #5993, #5994, #6019, #6454 by @oneo-me, @houko, @Laotree, @carvalab, @henry-wm, @751836594)
- nsgotest: Isolate target file/URL actions, fix simulator logs and header presses, and align headless focus waits. (#4959, #4979, #5165, #5379, #5380, #5382, #5608, #5692, #5916, #5919, #5947, #5968, #5974, #5991, #5995, #6038, #6047, #6063 by @houko, @J4ck1e2000)
- nsgotest: Fix macOS popup screenshots, iOS/Android scroll steps, posted dialog presses, and offscreen audio/idle tests. (#6073, #6077, #6129, #6132, #6140, #6174, #6222, #6223, #6253, #6282, #6295, #6364, #6374, #6457 by @oneo-me, @houko)
- Core: Fix overlay and grid item widths, wrapping columns with `MaxHeight`, and lists that lose their focused row. (#6580, #6752, #6769, #6771 by @houko)
- Core: Fix `PanEvent.Position` in nested views and through transforms, and tooltips that stop updating. (#5674, #6768 by @oneo-me, @houko)
- Accessibility: Keep Tab and screen readers in tree order under `ZIndex` and recycled `List` rows. (#5277, #5278, #5279, #6602, #6617, #6620 by @oneo-me)
- Accessibility: Fix hidden canvas announcements, `DataTable` under VoiceOver, command palette rows, and Windows alerts. (#5519, #6487, #6623, #6873 by @oneo-me, @houko)
- Input: Fix `insert`, `printscreen`, and `f13`–`f20` keys, and Android's `LongPress` taking twice its time. (#6685 by @oneo-me)
- Components: Keep the fill of disabled checked controls and list and line numbers on one line, and wrap long first words. (#6426, #6428, #6750 by @houko, @oneo-me)
- Terminal: Open links with a tap on touch screens, and show Kitty images placed relative to a placeholder. (#5591, #6748 by @oneo-me)
- GPU: Copy every layer, slice, and block-compressed or depth texture, and keep BGRA colors in place on every backend. (#5325, #6699 by @oneo-me)
- GPU: Render to mip levels, layers, and 3D slices on more backends, and keep 4x views antialiased. (#5285, #5323, #6722, #6723 by @oneo-me)
- GPU: Fix WGSL side-effect order, helper barriers, vertex atomics, `PreciseMath` NaN, and Windows offscreen images. (#5453, #6579, #6687, #6715, #6726, #6778, #6784, #6792 by @oneo-me)
- Canvas: Keep geometric-precision text smooth beside emoji and joiners, and fade emoji with their letters. (#6230, #6639, #6649, #6678, #6683, #6684, #6691, #6698 by @oneo-me)
- Media: Keep Linux apps responsive when audio outputs or the sound server hang, and loops playing as outputs change. (#6502, #6808, #6809, #6811, #6819 by @oneo-me, @houko)
- Media: Keep Android loop points to the microsecond, and web and mini-game sounds evenly on time. (#5539, #6706, #6714 by @oneo-me)
- WebView: Lay out pages that load while hidden, and keep Android apps running without a WebView provider. (#5116, #5731, #6548 by @oneo-me, @houko)
- iOS: Keep a three-column `SplitView` from ending the app on iPad, and match its sliding columns' corners. (#6105, #6642, #6741 by @oneo-me)
- iOS: Fix nested scroll drags, sheets opened while another closes, keyboard insets and looks, and bar presses. (#5466, #5470, #5634, #6615, #6622, #6749, #6751 by @rxliuli, @oneo-me, @houko)
- Apple: Fix centered emoji on macOS 26, new windows covering the front one, and a hanging notification service. (#6397, #6494, #6525 by @houko)
- Apple: Let hosts release an embedded view in its `onError`. (#6657 by @houko)
- Android: Fix keyboard hand-off between pages, embedded safe areas, picked CSV files, and `Font.Language` in canvases. (#5496, #6553, #6609, #6610, #6611 by @houko, @oneo-me)
- Android: Leave a page's full screen by Escape or as its view hides, and restore the user's per-app language. (#5667, #5707 by @oneo-me)
- Linux: Fix clipped, indented, letter-spaced, and long-word text, placeholders, and long values in inputs. (#5137, #5939, #6427, #6575, #6717, #6718 by @oneo-me, @houko)
- Linux: Fix menu freezes and focus on GTK 4.14, window heights, clipped shadows, and quitting with nested GPU views. (#5206, #6472, #6558, #6592, #6636, #6664, #6720, #6736 by @oneo-me, @houko)
- Windows: Compose from the first letter, also in embedded views, and fix input menus and clicks by aligned text. (#5063, #6593, #6728, #6737, #6791 by @NemoAlex, @oneo-me)
- Windows & Linux: Select transformed text under the pointer, and run key bindings from Edit menu roles. (#5484, #5941, #6636 by @oneo-me)
- Web: Fix builds without Liquid Glass, pans on page blur, and clipped glass backdrops. (#5744, #6638, #6679 by @oneo-me, @houko)
- HarmonyOS & MiniProgram: Fix hit-testing of moving layers, font families, Han forms, and placeholders. (#5300, #5497, #5572, #6601, #6633 by @oneo-me)
- nsgotest: Fix `-offscreen` macOS runs, undo steps, second-window menus, and Return in multiline fields. (#5467, #6396, #6595, #6599, #6612, #6616, #6767 by @houko, @rxliuli, @oneo-me)
- nsgotest: Reach far views, pass over untouchable ones, end transitions between steps, and release finished subtests. (#5173, #5174, #6491, #6806, #6818, #6838, #6853, #6868 by @oneo-me, @houko)
- CLI: Show panics of Examples and `TestMain` in `nsgo test`, and align its web key and composition steps. (#6568, #6676 by @houko, @oneo-me)
- Apple: Fix macOS selection of transformed text, its scrolling while dragging, and multiline placeholders. (#6834, #6862, #6921 by @oneo-me)
- Android: Keep translucent text colors, and pack apps without NSGo's runtime with their activity aliases. (#6186, #6906, #6940 by @oneo-me)
- iOS: Let VoiceOver reach the options of a select, combobox, or date picker shown as a sheet. (#6882 by @houko)
- Linux: Play to the output `audio.SetOutputDevice` chooses, and launch AppImages with `DBusActivatable` set. (#5524, #6844, #6905 by @oneo-me)
- Linux: Launch Flatpaks from menus and through D-Bus activation, and install those with URL schemes or file types. (#6916, #6927 by @oneo-me)
- Web: Let a mouse drag select the selectable text of a pressable view. (#5530)
- Windows & Linux: Size growing multiline inputs to their lines, and on Windows follow `LineHeight` and stay fast. (#5943, #6810, #6856 by @oneo-me)
- Media: Keep apps on Apple and Windows responsive when an audio output does not answer. (#6843 by @oneo-me)
- GPU & Media: Load `file:` URLs with a drive or share on the software GPU, and refuse those naming another host. (#6879 by @oneo-me)
- GPU: Refuse formats and indirect draws on the software GPU that its features rule out. (#5340 by @oneo-me)
- macOS & Linux: Enable a context menu's editing and window items by the window it opened in, not the key window. (#6936, #6950, #6994 by @oneo-me)
- Windows: Keep translucent drag images' colors, and run the app menu's shortcuts in windows without a menu. (#6024, #6908 by @oneo-me)
- Web: Follow what other tabs write to an app's storage, in `localStorage` and IndexedDB. (#6291 by @oneo-me)
- nsgotest: Press a view at the end of a scroll view on Android, whose stretched edge took the press.
- Linux: Hide an auto-hiding menu bar once its menu closes, and keep focus as `NoActivate` panels show under sway. (#5621, #5953 by @oneo-me)
- Windows & Linux: Leave `YieldsToMenu` keys to the app menu's items in windows the app opened. (#6931 by @oneo-me)
- CLI: Build targets other than macOS with a notary key and no signing identity. (#6883, #6944 by @oneo-me)
- nsgotest: Follow a menu a second window sets in the headless macOS menu bar. (#6955 by @oneo-me)

### Security

- Re-verify mirror update manifests against the origin and adopt newer origin builds to prevent stale mirror pinning. (#4901 by @houko)
- Scope update manifest replay protection to the installation's own channels so other channels cannot mask replays. (#4901 by @houko)
- Reject update manifests naming a different application ID and emit the app ID from `nsgo build` and `nsgo sign updates`. (#4901 by @houko)
- Cap update downloads strictly at the signed byte length and fail sources that truncate payloads early. (#4901 by @houko)
- Restrict the macOS update helper to requests from the parent app and re-verify staged bundles before swapping. (#4901 by @houko)

### Migrating from 0.7

- `core.Color`: now `uint64` carrying semantic tokens, `CurrentColor`, and `ParseColor("color-mix(...)")`; remove `DeferredColors`, `ColorValue`, `ParseColorValue`, and `PaintDeferred`, and call `cx.ResolveColor(c)` before `.Components()` or `.Dark()`.
- `ui` stacks, text, icons, and fills: replace `Style.Box` / `ui.HStack` / `ui.Spacer` with `core.VStack` / `core.HStack` / `core.Spacer`, `ui.Text*` with `core.Text` (`core.Format`), `ui.Icon*` with `core.Icon`, and `ui.Colored`/`Filled` with `core.Color*`/`ui.Color*`.
- `ui` style helpers: `ui.FocusRing(cx)` → `ui.FocusRing()`, `ui.Hovered(cx, c)` → `ui.Hovered(c)`, `ui.CardStyle(cx)` → `ui.CardStyle`.
- `ui.Link.OnPress`: `func()` → `func(core.PressEvent)`.
- `core.View` wheel handling: `WheelNotchesOnly: true` → `WheelActivation: core.WheelActivation{Source: core.WheelNotches}`; `OnWheel: func(e core.WheelEvent)` → `OnWheel: func(e core.WheelEvent) bool`.
- `core.KeyframeAnimation`: set `Fill: core.AnimationFillForwards` (or `Both`) to retain the final keyframe after completion.
- `core.Ref.Evaluate`: pass a single JS expression; wrap multi-statement scripts in `(() => { ... })()`.
- `core.AccessibilityDocument`: replace `SelectionBounds` with `Runs` (`[]core.AccessibilityRun`) on the rendered `core.Text`.
- `base/richeditor`: set `Plugin.TakesEscape`, add `richeditor.Search(...)` to `Extensions`, update `RevealPosition(pos, align, animate)` and `CoordsAtPos(pos, side)`, and replace suggestion `CaptureKeys`/`LastKey`/`KeyCount` with `OnKey`.
- `gpu`: use `gpu.NewComputeRenderer` for headless Vulkan compute/ray queries, and pass an unaliased slice to `Device.WriteTexture` (which takes ownership without copying).
- `gpu` copies: use `ResolveTexture` between textures of different sample counts, and keep copies within their texture or buffer.
- WGSL: add parentheses where operators mix, such as `(a && b) || c` or `a << (b + c)`.
- `nsgotest`: turn on what a test of `NoGPUCompute` needs beyond WebGL 2 and GLES 3.0 with `nsgotest.EditGPUFeatures`.
- `apple.info`: move keys NSGo writes itself to the setting the error names, such as `apple.devices`.
- `nsgo build` on macOS: pass `-sign -` explicitly for ad-hoc signing when no signing identity is configured.
- `nsgotest`: read `ev.Pointer` from `PointerState`, use `[]HeaderSymbol` on `RightSymbols`, use `nsgotest.DrawingRenderer` instead of `RenderDrawing`, drop `ScrollHandle`, and set `Env{PopupMaterials: true}` for material popups.

```diff
// Unified semantic and deferred colors on core.Style
- mix, err := core.ParseColorValue("color-mix(in srgb, currentColor 50%, white)")
- s := core.Style{
-     DeferredColors: &core.DeferredColors{Background: core.CurrentColor},
-     Shadows:        []core.BoxShadow{{Spread: 2, DeferredColor: mix}},
- }
+ mix, err := core.ParseColor("color-mix(in srgb, currentColor 50%, white)")
+ s := core.Style{
+     Background: core.CurrentColor,
+     Shadows:    []core.BoxShadow{{Spread: 2, Color: mix}},
+ }
```

```diff
// Core stacks, text formatting, and wheel consumption
- ui.HStack("gap-2", ui.Textf("Count: %d", n), ui.Spacer())
+ core.HStack("gap-2", core.Text{ContentFunc: core.Format("Count: %d", n)}, core.Spacer{})

- core.View{WheelNotchesOnly: true, OnWheel: func(e core.WheelEvent) { handle(e) }}
+ core.View{
+     WheelActivation: core.WheelActivation{Source: core.WheelNotches},
+     OnWheel:         func(e core.WheelEvent) bool { return handle(e) },
+ }
```
