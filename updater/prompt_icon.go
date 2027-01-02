//go:build !nsgo_steam && !nsgo_noupdates && ((darwin && !ios) || windows || (linux && !android))

package updater

import "github.com/nsgo-dev/nsgo/core"

// iconImage shows the app's packaged icon.
func (p *prompt) iconImage() core.Node {
	return core.Image{
		TestID: "updater.icon.image",
		Source: core.ImageSource{Data: p.iconPNG},
		Style:  core.Style{Width: core.Pt(iconSize), Height: core.Pt(iconSize)},
		// The title beside it names the app.
		ElementsHidden: true,
		OnError:        p.iconFailed,
	}
}

// iconFailed shows the letter in place of an icon that does not decode.
func (p *prompt) iconFailed(error) { p.icon.Set(iconLetter) }
