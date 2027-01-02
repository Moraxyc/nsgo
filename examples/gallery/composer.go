package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"

	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

// composerPlayground is ui/chat's Composer alone, in each of its variants. Send starts a run that only Stop ends.
func composerPlayground(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	draft, running := core.NewSignal(cx, ""), core.NewSignal(cx, false)
	variant, lines := core.NewSignal(cx, chat.ComposerStacked), core.NewSignal(cx, 5.0)
	accessory, trailing := core.NewSignal(cx, false), core.NewSignal(cx, false)
	return Playground{Title: "Composer", UIOnly: true, Fill: true, Stage: func() core.Node {
		c := chat.Composer{Variant: variant.Get(), MaxLines: int(lines.Get()), Draft: draft.Get, OnDraftChange: draft.Set,
			Label: tr.ChatMessage(), Placeholder: tr.ChatPlaceholder(), SendLabel: tr.ChatSend(), StopLabel: tr.ChatStop(), TestID: "ui-composer",
			Running: running.Get, OnSend: func() { cx.Batch(func() { draft.Set(""); running.Set(true) }) }, OnStop: func() { running.Set(false) }}
		if accessory.Get() {
			c.Accessory = func(*core.Scope) core.Node {
				return chat.IconAction{Label: tr.ChatChooseAPhoto(), Icon: lucide.Paperclip, OnPress: func() {}}
			}
		}
		if trailing.Get() {
			c.Trailing = func(*core.Scope) core.Node {
				return chat.IconAction{Label: tr.ChatVoiceInput(), Icon: lucide.Mic, OnPress: func() {}}
			}
		}
		return c
	}, Knobs: []core.Node{
		choiceKnob("Variant", variant, options([]chat.ComposerVariant{chat.ComposerStacked, chat.ComposerInline}, "Stacked", "Inline")...),
		numberKnob("MaxLines", lines, 1, 10, 1),
		boolKnob("Accessory", accessory), boolKnob("Trailing", trailing), boolKnob("Running", running),
	}}
}
