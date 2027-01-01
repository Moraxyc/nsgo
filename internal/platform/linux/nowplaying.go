//go:build linux && !android

package linux

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

// Linux Now Playing publishes through the MPRIS 2 D-Bus specification
// (org.mpris.MediaPlayer2 and org.mpris.MediaPlayer2.Player at
// /org/mpris/MediaPlayer2) on a dedicated session-bus connection so clearing
// the publication or closing the window immediately releases the bus name and
// unregisters the objects.

const mprisIntrospection = `
<node>
  <interface name="org.mpris.MediaPlayer2">
    <method name="Raise"/>
    <method name="Quit"/>
    <property name="CanQuit" type="b" access="read"/>
    <property name="CanRaise" type="b" access="read"/>
    <property name="HasTrackList" type="b" access="read"/>
    <property name="Identity" type="s" access="read"/>
    <property name="DesktopEntry" type="s" access="read"/>
    <property name="SupportedUriSchemes" type="as" access="read"/>
    <property name="SupportedMimeTypes" type="as" access="read"/>
  </interface>
  <interface name="org.mpris.MediaPlayer2.Player">
    <method name="Next"/>
    <method name="Previous"/>
    <method name="Pause"/>
    <method name="PlayPause"/>
    <method name="Stop"/>
    <method name="Play"/>
    <method name="Seek"><arg name="Offset" type="x" direction="in"/></method>
    <method name="SetPosition"><arg name="TrackId" type="o" direction="in"/><arg name="Position" type="x" direction="in"/></method>
    <method name="OpenUri"><arg name="Uri" type="s" direction="in"/></method>
    <signal name="Seeked"><arg name="Position" type="x"/></signal>
    <property name="PlaybackStatus" type="s" access="read"/>
    <property name="Rate" type="d" access="readwrite"/>
    <property name="Metadata" type="a{sv}" access="read"/>
    <property name="Volume" type="d" access="readwrite"/>
    <property name="Position" type="x" access="read"/>
    <property name="MinimumRate" type="d" access="read"/>
    <property name="MaximumRate" type="d" access="read"/>
    <property name="CanGoNext" type="b" access="read"/>
    <property name="CanGoPrevious" type="b" access="read"/>
    <property name="CanPlay" type="b" access="read"/>
    <property name="CanPause" type="b" access="read"/>
    <property name="CanSeek" type="b" access="read"/>
    <property name="CanControl" type="b" access="read"/>
  </interface>
</node>`

var (
	gVariantGetInt64         func(v uintptr) int64
	gDBusConnectionFlushSync func(conn, cancellable uintptr, err *uintptr) int32
	mprisBind                = sync.OnceFunc(func() {
		trayBind()
		purego.RegisterLibFunc(&gVariantGetInt64, glibLib, "g_variant_get_int64")
		purego.RegisterLibFunc(&gDBusConnectionFlushSync, gioLib, "g_dbus_connection_flush_sync")
	})
	mprisNodeInfo      uintptr
	mprisVTable        = gDBusInterfaceVTable{}
	cbMPRISMethod      uintptr
	cbMPRISGetProperty uintptr
	cbMPRISSetProperty uintptr
	mprisCBOnce        sync.Once
	mprisInstanceSeq   atomic.Uint64
)

func ensureMPRISCallbacks() {
	mprisCBOnce.Do(func() {
		cbMPRISMethod = newCallback(mprisMethodCall)
		cbMPRISGetProperty = newCallback(mprisGetProperty)
		cbMPRISSetProperty = newCallback(mprisSetProperty)
		mprisVTable = gDBusInterfaceVTable{
			MethodCall:  cbMPRISMethod,
			GetProperty: cbMPRISGetProperty,
			SetProperty: cbMPRISSetProperty,
		}
	})
}

// mprisAvailable reports whether a session D-Bus address is reachable for
// MPRIS publication.
func mprisAvailable() bool {
	if openLibs() != nil {
		return false
	}
	mprisBind()
	const busSession = 2
	var err uintptr
	addrPtr := gDBusAddressGetForBusSync(busSession, 0, &err)
	if err != 0 {
		gErrorFree(err)
		return false
	}
	if addrPtr == 0 {
		return false
	}
	addr := goString(addrPtr)
	gFree(addrPtr)
	return addr != "" && !strings.HasPrefix(addr, "autolaunch:")
}

type linuxNowPlaying struct {
	bus         uintptr
	name        string
	owner       uint32
	rootRegID   uint32
	playerRegID uint32
	revision    uint32
	trackSeq    uint64
	trackID     string
	update      *driver.NowPlayingUpdate
	artwork     *driver.ImageSource
	artURL      string
	artFile     string
	artDir      string
	artGen      uint64
	loadCancel  context.CancelFunc
}

func (w *window) setNowPlaying(revision uint32, update *driver.NowPlayingUpdate) {
	if update == nil {
		w.clearNowPlaying()
		return
	}
	if w.nowPlaying == nil {
		w.nowPlaying = w.openNowPlaying()
	}
	n := w.nowPlaying
	if n == nil {
		return
	}
	prev := n.update
	n.revision = revision
	n.update = update
	if !sameMPRISTrack(prev, update) {
		n.trackSeq++
		n.trackID = fmt.Sprintf("%s%d", mprisTrackPrefix, n.trackSeq)
	}
	if !sameMPRISArtwork(n.artwork, update.Info.Artwork) {
		w.loadNowPlayingArtwork(n, update.Info.Artwork)
	}
	n.emitPropertiesChanged()
	if mprisShouldEmitSeeked(prev, update) {
		n.emitSeeked(mprisPositionUS(update, time.Now()))
	}
}

func (w *window) openNowPlaying() *linuxNowPlaying {
	if openLibs() != nil {
		return nil
	}
	ensureMPRISCallbacks()
	mprisBind()
	if mprisNodeInfo == 0 {
		var err uintptr
		mprisNodeInfo = gDBusNodeInfoNewForXML(cstr(mprisIntrospection), &err)
		if err != 0 {
			gErrorFree(err)
			mprisNodeInfo = 0
		}
	}
	if mprisNodeInfo == 0 {
		return nil
	}
	rootInfo := gDBusNodeInfoLookupInterface(mprisNodeInfo, cstr(mprisRootInterface))
	playerInfo := gDBusNodeInfoLookupInterface(mprisNodeInfo, cstr(mprisPlayerInterface))
	if rootInfo == 0 || playerInfo == 0 {
		return nil
	}
	bus := trayConnection()
	if bus == 0 {
		return nil
	}
	seq := mprisInstanceSeq.Add(1)
	instance := uint64(0)
	if seq > 1 {
		instance = seq
	}
	n := &linuxNowPlaying{
		bus:     bus,
		name:    mprisBusName(w.opts.ID, os.Getpid(), instance),
		trackID: mprisNoTrackPath,
	}
	var err uintptr
	n.rootRegID = gDBusConnectionRegisterObject(bus, cstr(mprisObjectPath), rootInfo, &mprisVTable, w.handle, 0, &err)
	if err != 0 {
		gErrorFree(err)
		err = 0
	}
	if n.rootRegID == 0 {
		closeTrayConnection(bus)
		return nil
	}
	n.playerRegID = gDBusConnectionRegisterObject(bus, cstr(mprisObjectPath), playerInfo, &mprisVTable, w.handle, 0, &err)
	if err != 0 {
		gErrorFree(err)
		err = 0
	}
	if n.playerRegID == 0 {
		gDBusConnectionUnregisterObject(bus, n.rootRegID)
		closeTrayConnection(bus)
		return nil
	}
	n.owner = gBusOwnNameOnConnection(bus, cstr(n.name), 0, 0, 0, w.handle, 0)
	return n
}

func (w *window) clearNowPlaying() {
	n := w.nowPlaying
	if n == nil {
		return
	}
	w.nowPlaying = nil
	n.close()
}

func (n *linuxNowPlaying) close() {
	if n.loadCancel != nil {
		n.loadCancel()
		n.loadCancel = nil
	}
	if n.bus != 0 {
		if n.playerRegID != 0 {
			gDBusConnectionUnregisterObject(n.bus, n.playerRegID)
			n.playerRegID = 0
		}
		if n.rootRegID != 0 {
			gDBusConnectionUnregisterObject(n.bus, n.rootRegID)
			n.rootRegID = 0
		}
		if n.owner != 0 {
			gBusUnownName(n.owner)
			n.owner = 0
		}
		var err uintptr
		gDBusConnectionFlushSync(n.bus, 0, &err)
		if err != 0 {
			gErrorFree(err)
		}
		closeTrayConnection(n.bus)
		n.bus = 0
	}
	n.clearArtworkFile()
	if n.artDir != "" {
		_ = os.RemoveAll(n.artDir)
		n.artDir = ""
	}
	n.update = nil
	n.artwork = nil
	n.artURL = ""
}

func (n *linuxNowPlaying) clearArtworkFile() {
	if n.artFile != "" {
		_ = os.Remove(n.artFile)
		n.artFile = ""
	}
}

func (w *window) loadNowPlayingArtwork(n *linuxNowPlaying, src *driver.ImageSource) {
	if n.loadCancel != nil {
		n.loadCancel()
		n.loadCancel = nil
	}
	n.artGen++
	gen := n.artGen
	n.artwork = src
	n.artURL = ""
	n.clearArtworkFile()
	if src == nil || src.Empty() {
		return
	}
	// Direct URLs without custom headers can be published immediately without
	// downloading or staging a temporary file.
	if src.Pixels == nil && len(src.Data) == 0 && src.Compressed == nil && src.Offscreen == nil && len(src.Headers) == 0 && src.URI != "" {
		if strings.HasPrefix(src.URI, "http://") || strings.HasPrefix(src.URI, "https://") || strings.HasPrefix(src.URI, "file://") {
			n.artURL = src.URI
			return
		}
		if path, err := driver.ResolveAssetPath(imageload.ResourceRoot, src.URI); err == nil && path != "" {
			n.artURL = driver.FilePathURL(path)
			return
		}
	}
	if n.artDir == "" {
		dir, err := os.MkdirTemp("", "nsgo-mpris-art-*")
		if err != nil {
			return
		}
		n.artDir = dir
	}
	artDir := n.artDir
	srcCopy := driver.CloneImageSource(*src)
	ctx, cancel := context.WithCancel(context.Background())
	n.loadCancel = cancel
	go func() {
		data, err := imageload.Load(ctx, imagedecode.AsPNG(srcCopy), nil)
		if err != nil || len(data) == 0 || ctx.Err() != nil {
			return
		}
		data = imagedecode.Upright(data)
		path := filepath.Join(artDir, fmt.Sprintf("art-%d.png", gen))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return
		}
		if !w.post(func() {
			if ctx.Err() != nil || w.nowPlaying != n || n.artGen != gen {
				_ = os.Remove(path)
				return
			}
			cancel()
			n.loadCancel = nil
			n.clearArtworkFile()
			n.artFile = path
			n.artURL = driver.FilePathURL(path)
			n.emitPropertiesChanged()
		}) {
			_ = os.Remove(path)
		}
	}()
}

func (n *linuxNowPlaying) emitPropertiesChanged() {
	if n.bus == 0 {
		return
	}
	caps := mprisCapabilities(n.update)
	rate, minRate, maxRate := mprisRate(n.update)
	changed := menuDict([]uintptr{
		menuDictEntry("PlaybackStatus", gVariantNewString(cstr(mprisPlaybackStatus(n.update)))),
		menuDictEntry("Rate", gVariantNewDouble(rate)),
		menuDictEntry("MinimumRate", gVariantNewDouble(minRate)),
		menuDictEntry("MaximumRate", gVariantNewDouble(maxRate)),
		menuDictEntry("Metadata", n.metadataVariant()),
		menuDictEntry("CanGoNext", gVariantNewBoolean(boolInt(caps.CanGoNext))),
		menuDictEntry("CanGoPrevious", gVariantNewBoolean(boolInt(caps.CanGoPrevious))),
		menuDictEntry("CanPlay", gVariantNewBoolean(boolInt(caps.CanPlay))),
		menuDictEntry("CanPause", gVariantNewBoolean(boolInt(caps.CanPause))),
		menuDictEntry("CanSeek", gVariantNewBoolean(boolInt(caps.CanSeek))),
		menuDictEntry("CanControl", gVariantNewBoolean(boolInt(caps.CanControl))),
	})
	params := []uintptr{
		gVariantNewString(cstr(mprisPlayerInterface)),
		changed,
		menuArray("s", nil),
	}
	var err uintptr
	gDBusConnectionEmitSignal(
		n.bus,
		nil,
		cstr(mprisObjectPath),
		cstr("org.freedesktop.DBus.Properties"),
		cstr("PropertiesChanged"),
		gVariantNewTuple(&params[0], uintptr(len(params))),
		&err,
	)
	if err != 0 {
		gErrorFree(err)
	}
}

func (n *linuxNowPlaying) emitSeeked(positionUS int64) {
	if n.bus == 0 {
		return
	}
	v := gVariantNewInt64(positionUS)
	var err uintptr
	gDBusConnectionEmitSignal(
		n.bus,
		nil,
		cstr(mprisObjectPath),
		cstr(mprisPlayerInterface),
		cstr("Seeked"),
		gVariantNewTuple(&v, 1),
		&err,
	)
	if err != 0 {
		gErrorFree(err)
	}
}

func (n *linuxNowPlaying) metadataVariant() uintptr {
	if n.update == nil {
		return menuDict(nil)
	}
	info := n.update.Info
	trackID := n.trackID
	if trackID == "" {
		trackID = mprisNoTrackPath
	}
	entries := []uintptr{
		menuDictEntry("mpris:trackid", gVariantNewObjectPath(cstr(trackID))),
	}
	if info.Title != "" {
		entries = append(entries, menuDictEntry("xesam:title", gVariantNewString(cstr(info.Title))))
	}
	if info.Artist != "" {
		artists := []uintptr{gVariantNewString(cstr(info.Artist))}
		entries = append(entries, menuDictEntry("xesam:artist", menuArray("s", artists)))
	}
	if info.Album != "" {
		entries = append(entries, menuDictEntry("xesam:album", gVariantNewString(cstr(info.Album))))
	}
	if info.Duration > 0 {
		entries = append(entries, menuDictEntry("mpris:length", gVariantNewInt64(info.Duration.Microseconds())))
	}
	if n.artURL != "" {
		entries = append(entries, menuDictEntry("mpris:artUrl", gVariantNewString(cstr(n.artURL))))
	}
	return menuDict(entries)
}

func mprisMethodCall(conn, sender, path, iface, method, params, invocation, data uintptr) {
	w := windowOf(data)
	var n *linuxNowPlaying
	if w != nil && !w.closing.Load() && w.nowPlaying != nil && w.nowPlaying.bus == conn {
		n = w.nowPlaying
	}
	if n == nil {
		trayError(invocation, "org.freedesktop.DBus.Error.UnknownObject", "no active media player")
		return
	}
	ifaceName := goString(iface)
	methodName := goString(method)
	if ifaceName == mprisRootInterface {
		if methodName == "Raise" && w.win != 0 {
			w.presentWindow()
		}
		returnTray(invocation)
		return
	}
	if ifaceName != mprisPlayerInterface {
		trayError(invocation, "org.freedesktop.DBus.Error.UnknownInterface", ifaceName)
		return
	}
	var trackID string
	var offsetOrPosUS int64
	switch methodName {
	case "Seek":
		if params != 0 && gVariantNChildren(params) >= 1 {
			child := gVariantGetChildValue(params, 0)
			offsetOrPosUS = gVariantGetInt64(child)
			gVariantUnref(child)
		}
	case "SetPosition":
		if params != 0 && gVariantNChildren(params) >= 2 {
			pathVal := gVariantGetChildValue(params, 0)
			if t := goString(gVariantGetTypeString(pathVal)); t == "o" || t == "s" {
				trackID = goString(gVariantGetString(pathVal, 0))
			}
			gVariantUnref(pathVal)
			child := gVariantGetChildValue(params, 1)
			offsetOrPosUS = gVariantGetInt64(child)
			gVariantUnref(child)
		}
	}
	if cmd, ok := mprisResolveMethod(n.update, methodName, n.trackID, trackID, offsetOrPosUS, time.Now()); ok && w.engine != nil {
		w.engine.Dispatch(driver.Event{
			Kind:  driver.EventMediaCommand,
			Count: n.revision,
			Data:  cmd,
		})
	}
	returnTray(invocation)
}

func mprisGetProperty(conn, sender, path, iface, property, errPtr, data uintptr) uintptr {
	w := windowOf(data)
	var n *linuxNowPlaying
	var title, appID string
	canRaise := false
	if w != nil && !w.closing.Load() {
		title, appID = w.opts.Title, w.opts.ID
		canRaise = w.win != 0
		if w.nowPlaying != nil && w.nowPlaying.bus == conn {
			n = w.nowPlaying
		}
	}
	if n == nil {
		n = &linuxNowPlaying{trackID: mprisNoTrackPath}
	}
	propName := goString(property)
	if goString(iface) == mprisRootInterface {
		switch propName {
		case "CanQuit":
			return gVariantNewBoolean(0)
		case "CanRaise":
			return gVariantNewBoolean(boolInt(canRaise))
		case "HasTrackList":
			return gVariantNewBoolean(0)
		case "Identity":
			return gVariantNewString(cstr(mprisIdentity(title, appID)))
		case "DesktopEntry":
			return gVariantNewString(cstr(desktopAppID(appID)))
		case "SupportedUriSchemes", "SupportedMimeTypes":
			return menuArray("s", nil)
		}
		return gVariantNewString(cstr(""))
	}
	caps := mprisCapabilities(n.update)
	rate, minRate, maxRate := mprisRate(n.update)
	switch propName {
	case "PlaybackStatus":
		return gVariantNewString(cstr(mprisPlaybackStatus(n.update)))
	case "Rate":
		return gVariantNewDouble(rate)
	case "Metadata":
		return n.metadataVariant()
	case "Volume":
		return gVariantNewDouble(1.0)
	case "Position":
		return gVariantNewInt64(mprisPositionUS(n.update, time.Now()))
	case "MinimumRate":
		return gVariantNewDouble(minRate)
	case "MaximumRate":
		return gVariantNewDouble(maxRate)
	case "CanGoNext":
		return gVariantNewBoolean(boolInt(caps.CanGoNext))
	case "CanGoPrevious":
		return gVariantNewBoolean(boolInt(caps.CanGoPrevious))
	case "CanPlay":
		return gVariantNewBoolean(boolInt(caps.CanPlay))
	case "CanPause":
		return gVariantNewBoolean(boolInt(caps.CanPause))
	case "CanSeek":
		return gVariantNewBoolean(boolInt(caps.CanSeek))
	case "CanControl":
		return gVariantNewBoolean(boolInt(caps.CanControl))
	}
	return gVariantNewString(cstr(""))
}

func mprisSetProperty(conn, sender, path, iface, property, value, errPtr, data uintptr) int32 {
	// Rate and Volume are declared readwrite by MPRIS 2, but core.NowPlaying
	// exposes no rate/volume mutation command; accept cleanly as a no-op.
	return 1
}
