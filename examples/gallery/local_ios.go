package main

import (
	"log"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/ui"
)

// An upgrade must not retain the old analytics identifier. No reporting client is linked on iOS.
func configureUsage(cx *core.Scope, _ *gallery) {
	if _, ok := cx.Storage().GetItem(installKey); ok {
		cx.Storage().RemoveItem(installKey)
	}
}

// Show the installed build locally without sending a request to a sample data provider.
func networkCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	return Card{Title: tr.SettingsAppInfo(), Description: tr.SettingsAppInfoDetail(), Children: []core.Node{
		appInfoControl(cx),
		ui.Button{Text: "log.Printf", Variant: ui.ButtonSecondary, OnPress: func() {
			info := core.App()
			log.Printf("NSGo Gallery %s (%s)", info.Version, info.Build)
		}},
		core.Text{Content: tr.SystemLogPrintfShowsInThe(), Style: core.Style{FontSize: 12, Color: ui.ColorFaint}},
	}}
}
