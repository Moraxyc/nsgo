package apk

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Manifest is what packaging fills into the runtime's manifest template.
type Manifest struct {
	Widgets []Widget
	Package string
	Label   string
	// Names are the app's name in its languages, by BCP 47 tag, "" for
	// the default, which the launcher lists it under in place of Label.
	Names       map[string]string
	VersionName string
	VersionCode int
	// URLSchemes are the app's own links, registered on the launcher activity.
	URLSchemes []string
	// AppLinks are HTTPS hosts registered for Android's verified App Links, each alone or with a path it takes, which a * at its end makes a prefix.
	AppLinks []string
	// FileTypes are the MIME types of the documents the launcher activity opens from other apps' content URIs.
	FileTypes []string
	// Shortcuts are static launcher shortcuts written to res/xml/shortcuts.xml.
	Shortcuts []Shortcut
	// ShareTypes are the MIME types registered for incoming text and files.
	ShareTypes []string
	// Icon is the launcher icon, an IconSize PNG; nil keeps the system's.
	Icon []byte
	// Adaptive is the adaptive launcher icon's layers, which @mipmap/ic_launcher names from API 26 on, Icon below it; nil leaves Icon alone.
	Adaptive *AdaptiveIcon
	// Theme replaces the application's theme, a framework style; empty
	// keeps the runtime's.
	Theme string
	// Launch styles the launcher activity's system splash screen on API 31 and later.
	Launch *LaunchScreen
	// Debuggable marks a test or automation dev build, whose launch intent may name the test or enable the automation test agent.
	Debuggable bool
	// CrashReportBuild enables Java crash reports with this release build number.
	CrashReportBuild string
	// PlayIntegrityProject is the Google Cloud project number written as
	// dev.oneo.nsgo.play_integrity_project meta-data for package attest.
	PlayIntegrityProject int64
	// Permissions are the permissions the app asks for beyond the
	// runtime's, by their full names.
	Permissions []string
	// MinSDK replaces the runtime's minSdkVersion when it is set.
	MinSDK int
	// ScreenOrientation sets NsgoActivity's android:screenOrientation, one of Android's manifest values; empty leaves it out.
	ScreenOrientation string
	// TargetSDK replaces the runtime's targetSdkVersion when it is set.
	TargetSDK int
	// InstallChannel records the distribution channel in the APK Signature
	// Scheme v2 Signing Block (for example, "appgallery" or "taptap").
	InstallChannel string
	// Cleartext permits plain HTTP to any host, overriding loopback-only policy.
	Cleartext bool
	// LoopbackCleartext permits HTTP only to loopback when Cleartext is false.
	LoopbackCleartext bool
	// NoBackup keeps the app's data out of backups (android:allowBackup="false") and, from Android 12, device transfers.
	NoBackup bool
	// Overlay declares the runtime's OverlayService, the specialUse foreground service an overlay over other apps takes, for an app that asks for SYSTEM_ALERT_WINDOW; Permissions name its FOREGROUND_SERVICE permissions.
	Overlay bool
	// Recording declares the runtime's RecordingService, the microphone foreground service microphone.RecordWAV records in, with the permissions it needs. An app without it declares no such service, as Google Play asks an app to justify each foreground-service type its manifest has.
	Recording bool
	// BackgroundDownloads declares the runtime's dataSync transfer service.
	BackgroundDownloads bool
	// DataSync declares the runtime's generic dataSync foreground service (mobile.StartDataSync) and its permissions.
	DataSync bool
	// MediaPlayback declares the runtime's mediaPlayback foreground service (MediaPlaybackService) and its permissions.
	MediaPlayback bool
	// Motion declares the finite shortService for explicit background motion.
	Motion bool
	// BackgroundRefresh declares the runtime's BackgroundRefreshService, the JobService core.OnBackgroundRefresh's handler runs in, as do presses of Widgets' buttons, with RECEIVE_BOOT_COMPLETED, which keeps its job across restarts of the device.
	BackgroundRefresh bool
	// BackgroundProcessing declares the runtime's BackgroundRefreshService for long constrained processing jobs (core.OnBackgroundProcessing) with RECEIVE_BOOT_COMPLETED.
	BackgroundProcessing bool
	// UnifiedPush declares what push messages come through (mobile.OnPush): the runtime's PushReceiver and PushRaiseService, which UnifiedPush distributors reach, its BackgroundRefreshService, whose jobs run the handler, and the query that finds the distributors.
	UnifiedPush bool
	// FCM, with UnifiedPush, declares what Google Play services or microG (GMS) reach as a distributor: the runtime's GmsPushReceiver, the permission GMS delivers to, the query that finds GMS and the meta-data GmsPush registers with.
	FCM FCM
	// Location declares the runtime's LocationService, the location foreground service a background location stream runs in (core.LocationOptions.Background), for an app whose Permissions name FOREGROUND_SERVICE_LOCATION; an app without it declares no such service, which Google Play would ask it to justify.
	Location bool
	// Libraries are the shared libraries of the device the app uses where it has them, by name, as uses-library elements that do not require them.
	Libraries []string
	// Game classifies the app as a game and declares its Game Mode XML.
	Game bool
	// Gamepad declares an optional gamepad and touchscreen.
	Gamepad bool
	// PlayGamesServerClientID writes dev.oneo.nsgo.play_games_server_client_id
	// into the manifest for gameservices.IdentityProof on Android.
	PlayGamesServerClientID string
	// AssetPacks are separately delivered modules of an Android App Bundle.
	AssetPacks []AssetPack
}

// recordingPermissions are what the runtime's recording service needs: the microphone, a foreground service, from Android 14 one of the microphone type, and from Android 13 the notifications the service's notification shows with, which RecordWAV asks for with the microphone.
var recordingPermissions = []string{
	"android.permission.RECORD_AUDIO",
	"android.permission.FOREGROUND_SERVICE",
	"android.permission.FOREGROUND_SERVICE_MICROPHONE",
	"android.permission.POST_NOTIFICATIONS",
}

// dataSyncPermissions are what the runtime's generic dataSync foreground service needs: a foreground service, from Android 14 one of the dataSync type, and from Android 13 POST_NOTIFICATIONS so the progress notification can show.
var dataSyncPermissions = []string{
	"android.permission.FOREGROUND_SERVICE",
	"android.permission.FOREGROUND_SERVICE_DATA_SYNC",
	"android.permission.POST_NOTIFICATIONS",
}

var mediaPlaybackPermissions = []string{
	"android.permission.FOREGROUND_SERVICE",
	"android.permission.FOREGROUND_SERVICE_MEDIA_PLAYBACK",
	"android.permission.POST_NOTIFICATIONS",
}

// The binary XML chunk and value types, from Android's ResourceTypes.h.
const (
	xmlHeader       = 0x0003
	stringPool      = 0x0001
	resourceMap     = 0x0180
	xmlStartNS      = 0x0100
	xmlEndNS        = 0x0101
	xmlStartElement = 0x0102
	xmlEndElement   = 0x0103
	xmlText         = 0x0104

	typeReference = 0x01
	typeString    = 0x03
	typeDimension = 0x05
	typeInt       = 0x10
	typeHex       = 0x11
	typeBool      = 0x12

	androidNS = "http://schemas.android.com/apk/res/android"
	noIndex   = ^uint32(0)
)

// attrSpec is one android:* attribute packaging can encode: the
// framework's resource ID for it, its binary type and how its XML value
// becomes the typed value. String attributes have no parse function.
type attrSpec struct {
	id    uint32
	kind  uint8
	parse func(string) (uint32, error)
}

// androidAttrs are the attributes the runtime's manifest uses, and those
// a manifest without the runtime needs besides. An attribute missing here
// fails the build instead of being dropped.
var androidAttrs = map[string]attrSpec{
	"includeFontPadding":  {16843103, typeBool, parseBool},
	"fontFamily":          {0x010103ac, typeString, nil},
	"textFontWeight":      {0x01010585, typeInt, parseInt},
	"textStyle":           {0x01010097, typeInt, parseInt},
	"appComponentFactory": {16844154, typeString, nil},
	"description":         {16842784, typeReference, parseResourceID},
	"id":                  {16842960, typeReference, parseResourceID},
	"layout_width":        {16842996, typeInt, parseLayoutSize},
	"layout_height":       {16842997, typeInt, parseLayoutSize},
	"scaleType":           {16843037, typeInt, parseInt},
	"initialLayout":       {16843345, typeReference, parseResourceID},
	"minWidth":            {16843071, typeDimension, parseDP},
	"minHeight":           {16843072, typeDimension, parseDP},
	"updatePeriodMillis":  {16843344, typeInt, parseInt},
	"resizeMode":          {16843619, typeInt, parseInt},
	"widgetCategory":      {16843716, typeInt, parseInt},
	"targetCellWidth":     {16844340, typeInt, parseInt},
	"targetCellHeight":    {16844341, typeInt, parseInt},
	"configure":           {0x0101025d, typeString, nil},
	"widgetFeatures":      {0x01010579, typeInt, parseInt},
	"excludeFromRecents":  {0x01010017, typeBool, parseBool},
	"versionCode":         {0x0101021b, typeInt, parseInt},
	"versionName":         {0x0101021c, typeString, nil},
	"minSdkVersion":       {0x0101020c, typeInt, parseInt},
	"targetSdkVersion":    {0x01010270, typeInt, parseInt},
	"name":                {0x01010003, typeString, nil},
	"launchMode":          {0x0101001d, typeInt, parseLaunchMode},
	"screenOrientation":   {0x0101001e, typeInt, parseScreenOrientation},
	"mimeType":            {0x01010026, typeString, nil},
	"scheme":              {0x01010027, typeString, nil},
	"host":                {0x01010028, typeString, nil},
	"path":                {0x0101002a, typeString, nil},
	"pathPrefix":          {0x0101002b, typeString, nil},
	"autoVerify":          {0x010104ee, typeBool, parseBool},
	"label":               {0x01010001, typeString, nil},
	"exported":            {0x01010010, typeBool, parseBool},
	"permission":          {0x01010006, typeString, nil},
	"stateNotNeeded":      {0x01010016, typeBool, parseBool},
	"authorities":         {0x01010018, typeString, nil},
	"grantUriPermissions": {0x0101001b, typeBool, parseBool},
	"theme":               {0x01010000, typeReference, parseStyle},
	"icon":                {0x01010002, typeReference, parseAppResource},
	"debuggable":          {0x0101000f, typeBool, parseBool},
	"required":            {0x0101028e, typeBool, parseBool},
	"appCategory":         {0x01010545, typeInt, parseAppCategory},
	"isGame":              {0x010103f4, typeBool, parseBool},
	"resource":            {0x01010025, typeReference, parseResourceID},

	"extractNativeLibs":           {0x010104ea, typeBool, parseBool},
	"supportsPictureInPicture":    {0x010104f7, typeBool, parseBool},
	"supportsRtl":                 {0x010103af, typeBool, parseBool},
	"enableOnBackInvokedCallback": {0x0101066c, typeBool, parseBool},
	"configChanges":               {0x0101001f, typeHex, parseConfigChanges},
	"windowSoftInputMode":         {0x0101022b, typeHex, parseSoftInputMode},
	"foregroundServiceType":       {0x01010599, typeHex, parseForegroundServiceType},
	"value":                       {0x01010024, typeString, nil},
	"drawable":                    {0x01010199, typeReference, parseAppResource},
	"networkSecurityConfig":       {0x01010527, typeReference, parseResourceID},
	"usesCleartextTraffic":        {0x010104ec, typeBool, parseBool},
	"allowBackup":                 {0x01010280, typeBool, parseBool},
	"dataExtractionRules":         {0x0101063e, typeReference, parseResourceID},
	"enabled":                     {0x0101000e, typeBool, parseBool},
	"shortcutId":                  {0x01010528, typeString, nil},
	"shortcutShortLabel":          {0x01010529, typeReference, parseResourceID},
	"shortcutLongLabel":           {0x0101052a, typeReference, parseResourceID},
	"action":                      {0x0101002d, typeString, nil},
	"targetActivity":              {0x01010202, typeString, nil},
	"targetPackage":               {0x01010021, typeString, nil},
	"targetClass":                 {0x0101002f, typeString, nil},
	"data":                        {0x0101002e, typeString, nil},
}

// foregroundServiceTypes are the ServiceInfo.FOREGROUND_SERVICE_TYPE_* names a service lists, as attrs_manifest.xml has them.
var foregroundServiceTypes = map[string]uint32{
	"dataSync":        0x1,
	"mediaPlayback":   0x2,
	"phoneCall":       0x4,
	"location":        0x8,
	"connectedDevice": 0x10,
	"mediaProjection": 0x20,
	"camera":          0x40,
	"microphone":      0x80,
	"health":          0x100,
	"remoteMessaging": 0x200,
	"systemExempted":  0x400,
	"shortService":    0x800,
	"fileManagement":  0x1000,
	"mediaProcessing": 0x2000,
	"specialUse":      0x40000000,
}

// The runtime's foreground services: RecordingService is the one microphone.RecordWAV records in (Manifest.Recording), of the microphone type, DataSyncService is the generic dataSync foreground service mobile.StartDataSync runs in (Manifest.DataSync), OverlayService the one overlays over other apps take (Manifest.Overlay), of the specialUse type, LocationService the one background location streams run in (Manifest.Location), of the location type, and OverlaySubtype the subtype of its specialUse type, which stores read.
const (
	RecordingService     = "dev.oneo.nsgo.RecordingService"
	DataSyncService      = "dev.oneo.nsgo.DataSyncService"
	MediaPlaybackService = "dev.oneo.nsgo.MediaPlaybackService"
	OverlayService       = "dev.oneo.nsgo.OverlayService"
	LocationService      = "dev.oneo.nsgo.LocationService"
	MotionService        = "dev.oneo.nsgo.MotionService"
	SensorRegionReceiver = "dev.oneo.nsgo.SensorRegionReceiver"
	// BackgroundRefreshService is the runtime's JobService for background refreshes (Manifest.BackgroundRefresh), and BootCompletedPermission what persists its job.
	BackgroundRefreshService = "dev.oneo.nsgo.BackgroundRefreshService"
	BootCompletedPermission  = "android.permission.RECEIVE_BOOT_COMPLETED"
	// PushReceiver hears UnifiedPush distributors, which bind to PushRaiseService as they send it a message (Manifest.UnifiedPush).
	PushReceiver     = "dev.oneo.nsgo.PushReceiver"
	PushRaiseService = "dev.oneo.nsgo.PushRaiseService"
	// PushRegisterAction is what a UnifiedPush distributor's receiver takes registrations by, and PushRaiseAction what it finds PushRaiseService by.
	PushRegisterAction = "org.unifiedpush.android.distributor.REGISTER"
	PushRaiseAction    = "org.unifiedpush.android.connector.RAISE_TO_FOREGROUND"
	OverlaySubtype     = "Keeps a window the user opened over other apps showing"
)

// FCM holds the Web Push gateway's public key and endpoint prefix.
type FCM struct {
	VAPID    string
	Endpoint string
}

const (
	// GmsPushReceiver hears GMS, which delivers to it with GmsSendPermission, and GmsPackage is what the query finds.
	GmsPushReceiver      = "dev.oneo.nsgo.GmsPushReceiver"
	GmsPackage           = "com.google.android.gms"
	GmsSendPermission    = "com.google.android.c2dm.permission.SEND"
	GmsReceivePermission = "com.google.android.c2dm.permission.RECEIVE"
	// FCMVAPIDMeta and FCMEndpointMeta are the application meta-data GmsPush reads.
	FCMVAPIDMeta    = "dev.oneo.nsgo.push.fcm_vapid"
	FCMEndpointMeta = "dev.oneo.nsgo.push.fcm_endpoint"
)

// GmsActions are what GMS sends GmsPushReceiver: messages and new tokens.
var GmsActions = []string{"com.google.android.c2dm.intent.RECEIVE", "com.google.android.c2dm.intent.REGISTRATION"}

// PushActions are what UnifiedPush distributors send PushReceiver.
var PushActions = []string{
	"org.unifiedpush.android.connector.NEW_ENDPOINT",
	"org.unifiedpush.android.connector.MESSAGE",
	"org.unifiedpush.android.connector.UNREGISTERED",
	"org.unifiedpush.android.connector.REGISTRATION_FAILED",
}

// styles are the framework styles a manifest may name. A reference needs
// the framework's resource ID, which the SDK's aapt2 resolves; these stay
// stable across Android versions.
const (
	deviceDarkTheme  = 0x01030129 // Theme.DeviceDefault.NoActionBar
	deviceLightTheme = 0x0103012c // Theme.DeviceDefault.Light.NoActionBar
)

var styles = map[string]uint32{
	"@android:style/Theme.Translucent.NoTitleBar":          0x01030010,
	"@android:style/Theme.DeviceDefault.NoActionBar":       deviceDarkTheme,
	"@android:style/Theme.DeviceDefault.Light.NoActionBar": deviceLightTheme,
}

// configChanges are the ActivityInfo.CONFIG_* names a manifest lists.
var configChanges = map[string]uint32{
	"mcc":                0x0001,
	"mnc":                0x0002,
	"locale":             0x0004,
	"touchscreen":        0x0008,
	"keyboard":           0x0010,
	"keyboardHidden":     0x0020,
	"navigation":         0x0040,
	"orientation":        0x0080,
	"screenLayout":       0x0100,
	"uiMode":             0x0200,
	"screenSize":         0x0400,
	"smallestScreenSize": 0x0800,
	"density":            0x1000,
	"layoutDirection":    0x2000,
	"fontScale":          0x40000000,
}

// softInputModes are the WindowManager.LayoutParams SOFT_INPUT_* names a
// manifest lists.
var softInputModes = map[string]uint32{
	"stateUnspecified":   0x00,
	"stateUnchanged":     0x01,
	"stateHidden":        0x02,
	"stateAlwaysHidden":  0x03,
	"stateVisible":       0x04,
	"stateAlwaysVisible": 0x05,
	"adjustUnspecified":  0x00,
	"adjustResize":       0x10,
	"adjustPan":          0x20,
	"adjustNothing":      0x30,
}

// EncodeManifest turns a readable manifest, the runtime's or that of an app
// without NSGo's runtime, into the binary XML an APK carries, with the app's
// package, version and label set. Only a manifest that declares the runtime's
// NsgoActivity gains the runtime's SensorRegionReceiver, and a provider keeps
// the authority it names: the first that names none gets <package>.nsgo.files.
func EncodeManifest(template []byte, m Manifest) ([]byte, error) {
	root, err := appManifest(template, m)
	if err != nil {
		return nil, err
	}
	return encodeXML(root, m.Icon != nil)
}

func encodeXML(root *node, icon bool) ([]byte, error) {
	e := &encoder{index: map[string]int{}, icon: icon}
	// Attribute names come first in the string pool: the resource map
	// that gives each one its framework ID is indexed by pool position.
	// It ascends by resource ID, as aapt2 writes it and the system reads
	// it, so the document may order its attributes freely.
	names := attrNames(root)
	slices.SortFunc(names, func(a, b string) int { return cmp.Compare(androidAttrs[a].id, androidAttrs[b].id) })
	for _, name := range names {
		e.str(name)
		e.ids = append(e.ids, androidAttrs[name].id)
	}

	if len(names) > 0 {
		e.namespace(xmlStartNS, e.str("android"), e.str(androidNS))
	}
	if err := e.element(root); err != nil {
		return nil, err
	}
	if len(names) > 0 {
		e.namespace(xmlEndNS, e.str("android"), e.str(androidNS))
	}

	pool := e.pool()
	var out bytes.Buffer
	put := func(v any) { binary.Write(&out, binary.LittleEndian, v) }
	put(uint16(xmlHeader))
	put(uint16(8))
	put(uint32(8 + pool.Len() + 8 + 4*len(e.ids) + e.chunks.Len()))
	out.Write(pool.Bytes())
	put(uint16(resourceMap))
	put(uint16(8))
	put(uint32(8 + 4*len(e.ids)))
	for _, id := range e.ids {
		put(id)
	}
	out.Write(e.chunks.Bytes())
	return out.Bytes(), nil
}

// appManifest is template, the runtime's manifest or an app's own, with m filled in.
func appManifest(template []byte, m Manifest) (*node, error) {
	if err := validPackage(m.Package); err != nil {
		return nil, err
	}
	// The table holds the adaptive icon's layers beside the legacy icon, @mipmap/ic_launcher's value before API 26.
	if m.Adaptive != nil && m.Icon == nil {
		return nil, errors.New("manifest: an adaptive icon needs Icon too")
	}
	root, err := parseXML(template)
	if err != nil {
		return nil, err
	}
	if root.name.Local != "manifest" {
		return nil, fmt.Errorf("manifest: root element is %q, want manifest", root.name.Local)
	}
	setAttr(root, "", "package", m.Package)
	setAttr(root, androidNS, "versionCode", strconv.Itoa(m.VersionCode))
	setAttr(root, androidNS, "versionName", m.VersionName)
	app := child(root, "application")
	if app == nil {
		return nil, errors.New("manifest: no application element")
	}
	if len(m.Names) > 0 {
		setAttr(app, androidNS, "label", nameResource)
	} else {
		setAttr(app, androidNS, "label", m.Label)
	}
	if err := addWidgets(app, m); err != nil {
		return nil, err
	}
	if m.Theme != "" {
		setAttr(app, androidNS, "theme", m.Theme)
	}
	if m.Launch != nil {
		activity := child(app, "activity")
		if activity == nil {
			return nil, errors.New("manifest: no launcher activity for launch screen")
		}
		setAttr(activity, androidNS, "theme", fmt.Sprintf("@0x%08x", launchStyleID(m)))
	}
	if m.Debuggable {
		setAttr(app, androidNS, "debuggable", "true")
	}
	if m.CrashReportBuild != "" {
		meta := &node{name: xml.Name{Local: "meta-data"}}
		setAttr(meta, androidNS, "name", "dev.oneo.nsgo.crash_report_build")
		setAttr(meta, androidNS, "value", m.CrashReportBuild)
		app.kids = append(app.kids, meta)
	}
	if m.PlayIntegrityProject > 0 {
		meta := &node{name: xml.Name{Local: "meta-data"}}
		setAttr(meta, androidNS, "name", "dev.oneo.nsgo.play_integrity_project")
		setAttr(meta, androidNS, "value", strconv.FormatInt(m.PlayIntegrityProject, 10))
		app.kids = append(app.kids, meta)
	}
	if m.PlayGamesServerClientID != "" {
		meta := &node{name: xml.Name{Local: "meta-data"}}
		setAttr(meta, androidNS, "name", "dev.oneo.nsgo.play_games_server_client_id")
		setAttr(meta, androidNS, "value", m.PlayGamesServerClientID)
		app.kids = append(app.kids, meta)
	}
	for _, p := range app.kids {
		if p.name.Local == "provider" && !hasAttr(p, androidNS, "authorities") {
			// Each app's provider needs an authority of its own. It follows the provider's name, as an App Bundle keeps the attributes' order.
			authority := xml.Attr{Name: xml.Name{Space: androidNS, Local: "authorities"}, Value: m.Package + ".nsgo.files"}
			p.attrs = slices.Insert(p.attrs, min(1, len(p.attrs)), authority)
			break
		}
	}
	if m.Icon != nil {
		setAttr(app, androidNS, "icon", iconResource)
	}
	if m.Cleartext {
		setAttr(app, androidNS, "usesCleartextTraffic", "true")
	}
	if m.networkPolicy() {
		setAttr(app, androidNS, "networkSecurityConfig", fmt.Sprintf("@0x%08x", xmlResourceID(m)))
	}
	if m.NoBackup {
		setAttr(app, androidNS, "allowBackup", "false")
	}
	if m.dataExtractionRules() {
		setAttr(app, androidNS, "dataExtractionRules", fmt.Sprintf("@0x%08x", m.dataExtractionResourceID()))
	}
	if m.Game {
		setAttr(app, androidNS, "appCategory", "game")
		setAttr(app, androidNS, "isGame", "true")
		meta := &node{name: xml.Name{Local: "meta-data"}}
		setAttr(meta, androidNS, "name", "android.game_mode_config")
		id := xmlResourceID(m)
		if m.networkPolicy() {
			id++
		}
		setAttr(meta, androidNS, "resource", fmt.Sprintf("@0x%08x", id))
		app.kids = append(app.kids, meta)
	}
	if m.Gamepad {
		for _, feature := range []string{"android.hardware.gamepad", "android.hardware.touchscreen"} {
			use := &node{name: xml.Name{Local: "uses-feature"}}
			setAttr(use, androidNS, "name", feature)
			setAttr(use, androidNS, "required", "false")
			root.kids = slices.Insert(root.kids, slices.Index(root.kids, app), use)
		}
	}
	launcher := xml.Attr{Name: xml.Name{Space: androidNS, Local: "name"}, Value: "dev.oneo.nsgo.NsgoActivity"}
	if activity := child(app, "activity"); activity != nil && slices.Contains(activity.attrs, launcher) {
		// Standalone apps keep a single NsgoActivity task so relaunches, links, shortcuts and shares never stack a second engine.
		setAttr(activity, androidNS, "launchMode", "singleTask")
		if m.ScreenOrientation != "" {
			setAttr(activity, androidNS, "screenOrientation", m.ScreenOrientation)
		}
	} else if m.ScreenOrientation != "" {
		return nil, errors.New("manifest: no NsgoActivity for the screen orientation")
	}
	if len(m.URLSchemes) > 0 || len(m.AppLinks) > 0 || len(m.FileTypes) > 0 || len(m.ShareTypes) > 0 || len(m.Shortcuts) > 0 {
		activity := child(app, "activity")
		if activity == nil || !slices.Contains(activity.attrs, launcher) {
			return nil, errors.New("manifest: no NsgoActivity for URL schemes, App Links, file types, shortcuts or incoming shares")
		}
		for _, scheme := range m.URLSchemes {
			activity.kids = append(activity.kids, openLinkFilter(scheme))
		}
		for _, link := range m.AppLinks {
			host, path, hasPath := strings.Cut(link, "/")
			filter := openLinkFilter("https")
			setAttr(filter, androidNS, "autoVerify", "true")
			data := child(filter, "data")
			setAttr(data, androidNS, "host", host)
			if prefix, ok := strings.CutSuffix(path, "*"); ok {
				setAttr(data, androidNS, "pathPrefix", "/"+prefix)
			} else if hasPath {
				setAttr(data, androidNS, "path", "/"+path)
			}
			activity.kids = append(activity.kids, filter)
		}
		if len(m.FileTypes) > 0 {
			activity.kids = append(activity.kids, openFileFilter(m.FileTypes))
		}
		if len(m.ShareTypes) > 0 {
			activity.kids = append(activity.kids, shareFilter(m.ShareTypes))
		}
		if len(m.Shortcuts) > 0 {
			meta := &node{name: xml.Name{Local: "meta-data"}}
			setAttr(meta, androidNS, "name", shortcutsMetaName)
			setAttr(meta, androidNS, "resource", fmt.Sprintf("@0x%08x", m.shortcutsXMLResourceID()))
			activity.kids = append(activity.kids, meta)
		}
	}
	perms := m.Permissions
	if m.Motion {
		perms = append(slices.Clip(perms), "android.permission.FOREGROUND_SERVICE")
	}
	if m.Recording {
		perms = append(slices.Clip(perms), recordingPermissions...)
	}
	if m.BackgroundDownloads {
		perms = append(slices.Clip(perms), "android.permission.FOREGROUND_SERVICE",
			"android.permission.FOREGROUND_SERVICE_DATA_SYNC", "android.permission.POST_NOTIFICATIONS")
	}
	if m.DataSync {
		perms = append(slices.Clip(perms), dataSyncPermissions...)
	}
	if m.MediaPlayback {
		perms = append(slices.Clip(perms), mediaPlaybackPermissions...)
	}
	if m.BackgroundRefresh || m.BackgroundProcessing {
		perms = append(slices.Clip(perms), BootCompletedPermission)
	}
	gms := m.UnifiedPush && m.FCM.VAPID != ""
	if gms {
		perms = append(slices.Clip(perms), GmsReceivePermission)
	}
	for _, perm := range perms {
		if err := validPermission(perm); err != nil {
			return nil, err
		}
		if !asksFor(root, perm) {
			// Before the application, as the runtime's own.
			use := &node{name: xml.Name{Local: "uses-permission"}}
			setAttr(use, androidNS, "name", perm)
			i := slices.Index(root.kids, app)
			root.kids = slices.Insert(root.kids, i, use)
		}
	}
	if m.Recording {
		app.kids = append(app.kids, foregroundService(RecordingService, "microphone"))
	}
	if m.BackgroundDownloads {
		app.kids = append(app.kids, foregroundService("dev.oneo.nsgo.BackgroundDownloadService", "dataSync"))
	}
	if m.DataSync {
		app.kids = append(app.kids, foregroundService(DataSyncService, "dataSync"))
	}
	if m.MediaPlayback {
		app.kids = append(app.kids, foregroundService(MediaPlaybackService, "mediaPlayback"))
	}
	if m.Location {
		app.kids = append(app.kids, foregroundService(LocationService, "location"))
	}
	if m.Motion {
		app.kids = append(app.kids, foregroundService(MotionService, "shortService"))
	}
	if m.UnifiedPush {
		queries := child(root, "queries")
		if queries == nil {
			return nil, errors.New("manifest: no queries element")
		}
		queries.kids = append(queries.kids, withActions("intent", PushRegisterAction))
		for _, c := range []struct {
			tag, name string
			actions   []string
		}{{"receiver", PushReceiver, PushActions}, {"service", PushRaiseService, []string{PushRaiseAction}}} {
			component := &node{name: xml.Name{Local: c.tag}, kids: []*node{withActions("intent-filter", c.actions...)}}
			setAttr(component, androidNS, "name", c.name)
			// Distributors are other apps.
			setAttr(component, androidNS, "exported", "true")
			app.kids = append(app.kids, component)
		}
	}
	if gms {
		queries := child(root, "queries")
		pkg := &node{name: xml.Name{Local: "package"}}
		setAttr(pkg, androidNS, "name", GmsPackage)
		queries.kids = append(queries.kids, pkg)
		receiver := &node{name: xml.Name{Local: "receiver"}, kids: []*node{withActions("intent-filter", GmsActions...)}}
		setAttr(receiver, androidNS, "name", GmsPushReceiver)
		// GMS is another app, which alone holds the permission.
		setAttr(receiver, androidNS, "exported", "true")
		setAttr(receiver, androidNS, "permission", GmsSendPermission)
		app.kids = append(app.kids, receiver)
		for _, meta := range [][2]string{{FCMVAPIDMeta, m.FCM.VAPID}, {FCMEndpointMeta, m.FCM.Endpoint}} {
			n := &node{name: xml.Name{Local: "meta-data"}}
			setAttr(n, androidNS, "name", meta[0])
			setAttr(n, androidNS, "value", meta[1])
			app.kids = append(app.kids, n)
		}
	}
	if m.BackgroundRefresh || m.BackgroundProcessing || m.UnifiedPush || len(m.Widgets) > 0 {
		job := &node{name: xml.Name{Local: "service"}}
		setAttr(job, androidNS, "name", BackgroundRefreshService)
		setAttr(job, androidNS, "exported", "false")
		setAttr(job, androidNS, "permission", "android.permission.BIND_JOB_SERVICE")
		if m.BackgroundRefresh {
			meta := &node{name: xml.Name{Local: "meta-data"}}
			setAttr(meta, androidNS, "name", "dev.oneo.nsgo.background.refresh")
			setAttr(meta, androidNS, "value", "true")
			job.kids = append(job.kids, meta)
		}
		if m.BackgroundProcessing {
			meta := &node{name: xml.Name{Local: "meta-data"}}
			setAttr(meta, androidNS, "name", "dev.oneo.nsgo.background.processing")
			setAttr(meta, androidNS, "value", "true")
			job.kids = append(job.kids, meta)
		}
		if m.UnifiedPush {
			meta := &node{name: xml.Name{Local: "meta-data"}}
			setAttr(meta, androidNS, "name", "dev.oneo.nsgo.background.push")
			setAttr(meta, androidNS, "value", "true")
			job.kids = append(job.kids, meta)
		}
		if len(m.Widgets) > 0 {
			meta := &node{name: xml.Name{Local: "meta-data"}}
			setAttr(meta, androidNS, "name", "dev.oneo.nsgo.background.widgets")
			setAttr(meta, androidNS, "value", "true")
			job.kids = append(job.kids, meta)
		}
		app.kids = append(app.kids, job)
	}
	if slices.ContainsFunc(app.kids, func(n *node) bool { return n.name.Local == "activity" && slices.Contains(n.attrs, launcher) }) {
		// A manifest without NsgoActivity is of an app without the runtime, whose dex has no such class.
		receiver := &node{name: xml.Name{Local: "receiver"}}
		setAttr(receiver, androidNS, "name", SensorRegionReceiver)
		setAttr(receiver, androidNS, "exported", "false")
		app.kids = append(app.kids, receiver)
	}
	if m.Overlay {
		service := foregroundService(OverlayService, "specialUse")
		property := &node{name: xml.Name{Local: "property"}}
		setAttr(property, androidNS, "name", "android.app.PROPERTY_SPECIAL_USE_FGS_SUBTYPE")
		setAttr(property, androidNS, "value", OverlaySubtype)
		service.kids = append(service.kids, property)
		app.kids = append(app.kids, service)
	}
	for _, lib := range m.Libraries {
		if err := validPackage(lib); err != nil {
			return nil, fmt.Errorf("library %q is not a library's name", lib)
		}
		use := &node{name: xml.Name{Local: "uses-library"}}
		setAttr(use, androidNS, "name", lib)
		setAttr(use, androidNS, "required", "false")
		app.kids = append(app.kids, use)
	}
	if m.MinSDK > 0 || m.TargetSDK > 0 {
		sdk := child(root, "uses-sdk")
		if sdk == nil {
			return nil, errors.New("manifest: no uses-sdk element")
		}
		if m.MinSDK > 0 {
			setAttr(sdk, androidNS, "minSdkVersion", strconv.Itoa(m.MinSDK))
		}
		if m.TargetSDK > 0 {
			setAttr(sdk, androidNS, "targetSdkVersion", strconv.Itoa(m.TargetSDK))
		}
	}
	return root, nil
}

// withActions is a tag element, such as an intent-filter, that names actions.
func withActions(tag string, actions ...string) *node {
	n := &node{name: xml.Name{Local: tag}}
	for _, name := range actions {
		action := &node{name: xml.Name{Local: "action"}}
		setAttr(action, androidNS, "name", name)
		n.kids = append(n.kids, action)
	}
	return n
}

func openLinkFilter(scheme string) *node {
	filter := &node{name: xml.Name{Local: "intent-filter"}}
	for _, element := range []struct{ tag, attr, value string }{
		{"action", "name", "android.intent.action.VIEW"},
		{"category", "name", "android.intent.category.DEFAULT"},
		{"category", "name", "android.intent.category.BROWSABLE"},
		{"data", "scheme", scheme},
	} {
		kid := &node{name: xml.Name{Local: element.tag}}
		setAttr(kid, androidNS, element.attr, element.value)
		filter.kids = append(filter.kids, kid)
	}
	return filter
}

func shareFilter(types []string) *node {
	return typeFilter([]string{"android.intent.action.SEND", "android.intent.action.SEND_MULTIPLE"}, "", types)
}

// openFileFilter takes documents by content URI alone: a file: URI names a path the sender has no way to grant. Links cannot open it, as it is not BROWSABLE.
func openFileFilter(types []string) *node {
	return typeFilter([]string{"android.intent.action.VIEW"}, "content", types)
}

func typeFilter(actions []string, scheme string, types []string) *node {
	filter := &node{name: xml.Name{Local: "intent-filter"}}
	add := func(tag, attr, value string) {
		kid := &node{name: xml.Name{Local: tag}}
		setAttr(kid, androidNS, attr, value)
		filter.kids = append(filter.kids, kid)
	}
	for _, action := range actions {
		add("action", "name", action)
	}
	add("category", "name", "android.intent.category.DEFAULT")
	if scheme != "" {
		add("data", "scheme", scheme)
	}
	for _, media := range types {
		add("data", "mimeType", media)
	}
	return filter
}

func parseLaunchMode(s string) (uint32, error) {
	if s == "singleTask" {
		return 2, nil // ActivityInfo.LAUNCH_SINGLE_TASK.
	}
	return 0, fmt.Errorf("unknown launch mode %q", s)
}

// screenOrientations are ActivityInfo's SCREEN_ORIENTATION_* values, by the names attrs_manifest.xml gives android:screenOrientation.
var screenOrientations = map[string]int32{
	"unspecified":      -1,
	"landscape":        0,
	"portrait":         1,
	"user":             2,
	"behind":           3,
	"sensor":           4,
	"nosensor":         5,
	"sensorLandscape":  6,
	"sensorPortrait":   7,
	"reverseLandscape": 8,
	"reversePortrait":  9,
	"fullSensor":       10,
	"userLandscape":    11,
	"userPortrait":     12,
	"fullUser":         13,
	"locked":           14,
}

func parseScreenOrientation(s string) (uint32, error) {
	if v, ok := screenOrientations[s]; ok {
		return uint32(v), nil
	}
	return 0, fmt.Errorf("unknown screen orientation %q", s)
}

// foregroundService declares the runtime's service name, not exported, as a foreground service of types, names of foregroundServiceTypes.
func foregroundService(name, types string) *node {
	service := &node{name: xml.Name{Local: "service"}}
	setAttr(service, androidNS, "name", name)
	setAttr(service, androidNS, "exported", "false")
	setAttr(service, androidNS, "foregroundServiceType", types)
	return service
}

// validPackage rejects IDs Android cannot install.
func validPackage(id string) error {
	parts := strings.Split(id, ".")
	if len(parts) < 2 {
		return fmt.Errorf("id %q is not an Android package name: it needs a dot", id)
	}
	for _, part := range parts {
		if part == "" {
			return fmt.Errorf("id %q is not an Android package name: it has an empty part", id)
		}
		for i, r := range part {
			letter := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
			digit := r >= '0' && r <= '9'
			if !letter && !(digit && i > 0) {
				return fmt.Errorf("id %q is not an Android package name: %q is not a Java identifier", id, part)
			}
		}
	}
	return nil
}

// validPermission checks that perm names a permission: dotted Java
// identifiers, as android.permission.CAMERA.
func validPermission(perm string) error {
	if err := validPackage(perm); err != nil {
		return fmt.Errorf("permission %q is not a permission's name", perm)
	}
	return nil
}

// asksFor reports whether the manifest root already asks for perm.
func asksFor(root *node, perm string) bool {
	for _, kid := range root.kids {
		if kid.name.Local != "uses-permission" {
			continue
		}
		for _, a := range kid.attrs {
			if a.Name.Space == androidNS && a.Name.Local == "name" && a.Value == perm {
				return true
			}
		}
	}
	return false
}

func parseInt(s string) (uint32, error) {
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number", s)
	}
	return uint32(v), nil
}

func parseBool(s string) (uint32, error) {
	v, err := strconv.ParseBool(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not true or false", s)
	}
	if v {
		return ^uint32(0), nil
	}
	return 0, nil
}

// parseAppResource resolves a reference to the app's own resources,
// which the table packaging writes defines.
func parseAppResource(s string) (uint32, error) {
	id, ok := appResources[s]
	if !ok {
		return 0, fmt.Errorf("unknown resource %q", s)
	}
	return id, nil
}

// appResources are the resources of the app's table an attribute can refer to: the launcher icon and its adaptive layers.
var appResources = map[string]uint32{
	iconResource:       iconResourceID,
	foregroundResource: foregroundResourceID,
	backgroundResource: backgroundResourceID,
	monochromeResource: monochromeResourceID,
}

func parseResourceID(value string) (uint32, error) {
	id, err := strconv.ParseUint(strings.TrimPrefix(value, "@"), 0, 32)
	return uint32(id), err
}

func parseAppCategory(s string) (uint32, error) {
	if s == "game" {
		return 0, nil // ApplicationInfo.CATEGORY_GAME
	}
	return 0, fmt.Errorf("unknown app category %q", s)
}

func parseStyle(s string) (uint32, error) {
	if strings.HasPrefix(s, "@0x") {
		return parseResourceID(s)
	}
	id, ok := styles[s]
	if !ok {
		return 0, fmt.Errorf("unknown style %q", s)
	}
	return id, nil
}

// parseFlags ORs the names of a "|"-separated attribute, such as
// configChanges, that the system defines as a bit mask.
func parseFlags(table map[string]uint32) func(string) (uint32, error) {
	return func(s string) (uint32, error) {
		var v uint32
		for name := range strings.SplitSeq(s, "|") {
			bit, ok := table[strings.TrimSpace(name)]
			if !ok {
				return 0, fmt.Errorf("unknown flag %q", name)
			}
			v |= bit
		}
		return v, nil
	}
}

var (
	parseConfigChanges         = parseFlags(configChanges)
	parseSoftInputMode         = parseFlags(softInputModes)
	parseForegroundServiceType = parseFlags(foregroundServiceTypes)
)

// encoder builds the element chunks and the string pool they index.
type encoder struct {
	icon    bool // the table has the icon, before the names
	strings []string
	index   map[string]int
	ids     []uint32 // the framework ID of each leading attribute name
	chunks  bytes.Buffer
}

// str returns the string pool index of s, adding it when it is new.
func (e *encoder) str(s string) uint32 {
	if i, ok := e.index[s]; ok {
		return uint32(i)
	}
	e.index[s] = len(e.strings)
	e.strings = append(e.strings, s)
	return uint32(len(e.strings) - 1)
}

func (e *encoder) namespace(kind uint16, prefix, uri uint32) {
	write := func(v any) { binary.Write(&e.chunks, binary.LittleEndian, v) }
	write(kind)
	write(uint16(16))
	write(uint32(24))
	write(uint32(0))       // line
	write(uint32(noIndex)) // comment
	write(prefix)
	write(uri)
}

// attribute is one encoded attribute's name and typed value.
type attribute struct {
	ns   int32
	id   uint32 // the framework ID that orders it
	name uint32
	raw  int32
	kind uint8
	data uint32
}

// element writes n and its children, in the pre-order the system expects.
func (e *encoder) element(n *node) error {
	name := e.str(n.name.Local)
	attrs := make([]attribute, 0, len(n.attrs))
	for _, a := range n.attrs {
		if a.Name.Local == "xmlns" || a.Name.Space == "xmlns" {
			continue
		}
		attr := attribute{ns: -1, raw: -1}
		switch a.Name.Space {
		case androidNS:
			// An attribute's namespace is a string pool index of the URI.
			attr.ns = int32(e.str(androidNS))
			spec, ok := androidAttrs[a.Name.Local]
			if !ok {
				return fmt.Errorf("manifest: packaging does not know android:%s", a.Name.Local)
			}
			attr.id = spec.id
			attr.name = e.str(a.Name.Local)
			attr.kind = spec.kind
			if a.Name.Local == "label" && strings.HasPrefix(a.Value, "@0x") {
				attr.kind = typeReference
				var err error
				attr.data, err = parseResourceID(a.Value)
				if err != nil {
					return err
				}
				break
			}
			if a.Name.Local == "label" && a.Value == nameResource {
				attr.kind, attr.data = typeReference, nameResourceID(e.icon)
				break
			}
			if spec.kind == typeString {
				attr.data = e.str(a.Value)
				attr.raw = int32(attr.data)
				break
			}
			v, err := spec.parse(a.Value)
			if err != nil {
				return fmt.Errorf("manifest: android:%s: %w", a.Name.Local, err)
			}
			attr.data = v
		case "":
			attr.name = e.str(a.Name.Local)
			attr.kind = typeString
			attr.data = e.str(a.Value)
			attr.raw = int32(attr.data)
			if a.Name.Local == cleartextAttribute {
				value, err := parseBool(a.Value)
				if err != nil {
					return err
				}
				attr.kind, attr.data = typeBool, value
			}
		default:
			return fmt.Errorf("manifest: unknown namespace %q", a.Name.Space)
		}
		attrs = append(attrs, attr)
	}
	// The system binary-searches an element's attributes by resource ID,
	// so they ascend within the element as aapt2 writes them, and the
	// ones without a resource ID, such as package, come last.
	sort.SliceStable(attrs, func(i, j int) bool {
		if (attrs[i].id == 0) != (attrs[j].id == 0) {
			return attrs[j].id == 0
		}
		return attrs[i].id < attrs[j].id
	})

	w := func(v any) { binary.Write(&e.chunks, binary.LittleEndian, v) }
	w(uint16(xmlStartElement))
	w(uint16(16))
	w(uint32(16 + 20 + 20*len(attrs)))
	w(uint32(0))          // line
	w(uint32(noIndex))    // comment
	w(int32(-1))          // namespace
	w(name)               // element name
	w(uint16(20))         // attributeStart
	w(uint16(20))         // attributeSize
	w(uint16(len(attrs))) // attributeCount
	w(uint16(0))          // idIndex
	w(uint16(0))          // classIndex
	w(uint16(0))          // styleIndex
	for _, a := range attrs {
		w(a.ns)
		w(a.name)
		w(a.raw)
		w(uint16(8)) // Res_value size
		w(uint8(0))  // res0
		w(a.kind)
		w(a.data)
	}
	if n.text != "" {
		text := e.str(n.text)
		w(uint16(xmlText))
		w(uint16(16))
		w(uint32(28))
		w(uint32(0))       // line
		w(uint32(noIndex)) // comment
		w(text)
		w(uint16(8)) // Res_value size
		w(uint8(0))  // res0
		w(uint8(typeString))
		w(text)
	}
	for _, kid := range n.kids {
		if err := e.element(kid); err != nil {
			return err
		}
	}
	w(uint16(xmlEndElement))
	w(uint16(16))
	w(uint32(24))
	w(uint32(0))
	w(uint32(noIndex))
	w(int32(-1))
	w(name)
	return nil
}

// adaptiveIcon is res/mipmap-anydpi-v26/ic_launcher.xml's <adaptive-icon>, whose layers are the table's mipmaps, with the themed icon's monochrome layer when the app has one.
func adaptiveIcon(monochrome bool) *node {
	root := &node{name: xml.Name{Local: "adaptive-icon"}}
	layers := [][2]string{{"background", backgroundResource}, {"foreground", foregroundResource}}
	if monochrome {
		layers = append(layers, [2]string{"monochrome", monochromeResource})
	}
	for _, l := range layers {
		n := &node{name: xml.Name{Local: l[0]}}
		setAttr(n, androidNS, "drawable", l[1])
		root.kids = append(root.kids, n)
	}
	return root
}

// encodeAdaptiveIcon is the adaptive icon's binary XML, as an APK holds it.
func encodeAdaptiveIcon(monochrome bool) ([]byte, error) {
	return encodeXML(adaptiveIcon(monochrome), true)
}

// adaptiveFiles are the adaptive icon's files in an APK: its XML, binary, and its layers' PNGs.
func adaptiveFiles(adaptive *AdaptiveIcon) ([]File, error) {
	xml, err := encodeAdaptiveIcon(len(adaptive.Monochrome) > 0)
	if err != nil {
		return nil, err
	}
	return append([]File{{Name: adaptiveIconFile, Data: xml, Stored: true}}, adaptiveLayers(adaptive)...), nil
}

// adaptiveLayers are the adaptive icon's layer PNGs.
func adaptiveLayers(adaptive *AdaptiveIcon) []File {
	files := []File{
		{Name: foregroundFile, Data: adaptive.Foreground, Stored: true},
		{Name: backgroundFile, Data: adaptive.Background, Stored: true},
	}
	if len(adaptive.Monochrome) > 0 {
		files = append(files, File{Name: monochromeFile, Data: adaptive.Monochrome, Stored: true})
	}
	return files
}

// pool encodes the strings as a UTF-16 string pool, as aapt2 does.
func (e *encoder) pool() *bytes.Buffer {
	var strings bytes.Buffer
	write16 := func(v uint16) {
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], v)
		strings.Write(b[:])
	}
	offsets := make([]uint32, len(e.strings))
	for i, s := range e.strings {
		offsets[i] = uint32(strings.Len())
		units := utf16.Encode([]rune(s))
		// A string's length is one 16-bit word, or two when it does not
		// fit in 15 bits.
		if len(units) > 0x7fff {
			write16(uint16(0x8000 | len(units)>>16))
		}
		write16(uint16(len(units)))
		for _, u := range units {
			write16(u)
		}
		write16(0)
	}
	for strings.Len()%4 != 0 {
		strings.WriteByte(0)
	}

	start := 28 + 4*len(e.strings)
	out := new(bytes.Buffer)
	put := func(v any) { binary.Write(out, binary.LittleEndian, v) }
	put(uint16(stringPool))
	put(uint16(28))
	put(uint32(start + strings.Len()))
	put(uint32(len(e.strings)))
	put(uint32(0))     // styleCount
	put(uint32(0))     // UTF-16, unsorted
	put(uint32(start)) // stringsStart
	put(uint32(0))     // stylesStart
	for _, off := range offsets {
		put(off)
	}
	out.Write(strings.Bytes())
	return out
}

// node is the part of an XML document packaging needs.
type node struct {
	name  xml.Name
	attrs []xml.Attr
	kids  []*node
	text  string
}

func parseXML(data []byte) (*node, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var root *node
	var stack []*node
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("manifest: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{name: t.Name, attrs: t.Attr}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.kids = append(parent.kids, n)
			} else if root == nil {
				root = n
			} else {
				return nil, errors.New("manifest: more than one root element")
			}
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
	if root == nil {
		return nil, errors.New("manifest: no root element")
	}
	return root, nil
}

// attrNames lists the android:* attribute names in document order,
// without repeats. Their pool positions start at zero.
func attrNames(n *node) []string {
	var names []string
	seen := map[string]bool{}
	var walk func(*node)
	walk = func(n *node) {
		for _, a := range n.attrs {
			if a.Name.Space == androidNS && !seen[a.Name.Local] {
				seen[a.Name.Local] = true
				names = append(names, a.Name.Local)
			}
		}
		for _, kid := range n.kids {
			walk(kid)
		}
	}
	walk(n)
	return names
}

func child(n *node, name string) *node {
	for _, kid := range n.kids {
		if kid.name.Local == name {
			return kid
		}
	}
	return nil
}

func hasAttr(n *node, space, name string) bool {
	return slices.ContainsFunc(n.attrs, func(a xml.Attr) bool { return a.Name.Space == space && a.Name.Local == name })
}

// setAttr replaces an attribute's value, or adds the attribute.
func setAttr(n *node, space, name, value string) {
	for i, a := range n.attrs {
		if a.Name.Space == space && a.Name.Local == name {
			n.attrs[i].Value = value
			return
		}
	}
	n.attrs = append(n.attrs, xml.Attr{Name: xml.Name{Space: space, Local: name}, Value: value})
}
