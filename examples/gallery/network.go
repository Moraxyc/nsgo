//go:build !ios

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

type jsonPost struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

func networkCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	type result struct {
		posts []jsonPost
		line  string
		t     Tone
	}
	res := core.NewSignalFunc(cx, result{}, func(a, b result) bool { return false })
	loading := core.NewSignal(cx, false)
	load := func() {
		loading.Set(true)
		started := time.Now()
		// The request runs on a goroutine of its own; Post brings its
		// result back to the engine.
		go func() {
			r := result{t: ToneUp}
			resp, err := http.Get("https://jsonplaceholder.typicode.com/posts?_limit=3")
			if err != nil {
				r = result{line: err.Error(), t: ToneDanger}
			} else {
				defer resp.Body.Close()
				if err := json.NewDecoder(resp.Body).Decode(&r.posts); err != nil {
					r = result{line: err.Error(), t: ToneDanger}
				} else {
					r.line = fmt.Sprintf("HTTP %d · %d ms", resp.StatusCode, time.Since(started).Milliseconds())
					if resp.StatusCode >= 400 {
						r.t = ToneDanger
					}
				}
			}
			cx.Post(func() {
				// A failure keeps the posts loaded before.
				if r.posts == nil {
					r.posts = res.GetUntracked().posts
				}
				res.Set(r)
				loading.Set(false)
			})
		}()
	}
	return Card{Title: tr.SystemNetworkAndLogs(), Description: tr.SystemNetHttpOnAGoroutine(), Children: []core.Node{
		core.Dynamic(func(*core.Scope) core.Node {
			ps := res.Get().posts
			if len(ps) == 0 {
				return Caption{Label: tr.SystemThreePostsFromJsonplaceholderTypicode()}
			}
			var rows []core.Node
			for i, p := range ps {
				rows = append(rows, Appear{Index: i, Children: []core.Node{
					Row{First: i == 0, Children: []core.Node{
						core.Text{ContentFunc: core.Format("#%d", p.ID), Style: core.Style{FontSize: 13, Color: core.ColorAccent}},
						core.Text{Content: p.Title, MaxLines: 1, Style: core.Style{FlexGrow: 1, FontSize: 13, Color: core.ColorText}},
					}},
				}})
			}
			return core.VStack(core.Style{}, rows...)
		}),
		core.Dynamic(func(*core.Scope) core.Node {
			line, t := res.Get().line, res.Get().t
			if loading.Get() {
				line, t = "loading…", ToneNeutral
			}
			if line == "" {
				return core.Group{}
			}
			return core.HStack(
				core.Style{Gap: 8},
				core.View{Style: core.Style{Width: core.Pt(7), Height: core.Pt(7), CornerRadius: 3.5, Background: t.Role()}},
				core.Text{Content: line, MaxLines: 2, Style: core.Style{FlexGrow: 1, FontSize: 13, Color: t.Role()}},
			)
		}),
		core.HStack(
			core.Style{AlignItems: core.AlignStretch, Gap: 8},
			ui.Cell{Child: core.Dynamic(func(*core.Scope) core.Node {
				l := "http.Get"
				if loading.Get() {
					l = tr.SystemLoading()
				}
				return ui.Button{Text: l, Icon: lucide.ArrowDown, Disabled: loading.Get, OnPress: load}
			})},
			ui.Cell{Child: ui.Button{Text: "log.Printf", Variant: ui.ButtonSecondary, OnPress: func() {
				log.Printf("hello from the gallery at %s", time.Now().Format(time.RFC3339))
			}}},
		),
		core.Text{Content: tr.SystemLogPrintfShowsInThe(), Style: core.Style{FontSize: 12, Color: ui.ColorFaint}},
	}}
}
