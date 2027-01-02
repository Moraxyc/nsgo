//go:build !nsgo_steam && (nsgo_noupdates || !((darwin && !ios) || windows || (linux && !android)))

package updater

import "github.com/nsgo-dev/nsgo/core"

// iconImage is never asked for, as these builds have no driver.PackagedIcon. It is apart from the one that shows an icon, so that they do not link the drawing of images for it.
func (*prompt) iconImage() core.Node { return nil }
