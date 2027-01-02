package android

import (
	"errors"
	"fmt"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Protocol handshake versions, statuses, surface ID ranges, and feature flags.
// Kept in sync with Protocol.java (checked by TestJavaHandshakeConstantsMatchGo).
const (
	protocolVersion    uint32 = 2
	protocolMinVersion uint32 = 1

	handshakeAccepted byte = 0
	handshakeRejected byte = 1

	// surfaceClientBase is the first surface ID allocated by Java (NsgoEngine)
	// for independent attached NsgoView surfaces, keeping them disjoint from
	// Go-allocated overlay surface IDs (1..).
	surfaceClientBase uint32 = 0x40000000

	featExtendedMessages  uint64 = 1 << 0
	featBulkTransfer      uint64 = 1 << 1
	featMultiSurface      uint64 = 1 << 2
	featGenerationFencing uint64 = 1 << 3
	featProcessChannel    uint64 = 1 << 4
	featNativeCheckpoint  uint64 = 1 << 5
	featTextBatch         uint64 = 1 << 6
	// featClipboard is a runtime that reads extClipboard: sensitive writes and the clears of expiring ones.
	featClipboard uint64 = 1 << 7
	// featAppShortcuts is a runtime that reads extAppShortcuts and updates Android's ShortcutManager dynamic shortcuts.
	featAppShortcuts uint64 = 1 << 8
	// featVideoFrames marks a runtime that reads extVideoFrame and answers with msgVideoFrameReply; without it core.ExtractVideoFrame returns ErrVideoFrameUnsupported.
	featVideoFrames uint64 = 1 << 9
	// featInsertText marks a runtime that reads ITEM_INSERT_TEXT in mount batches (InputField.insertText).
	featInsertText uint64 = 1 << 10
	// featEditCommand marks a runtime that reads ITEM_EDIT_COMMAND in mount batches and gives the context menus of inputs that ask for them to the app (InputField.editCommand).
	featEditCommand uint64 = 1 << 11
	// featAssetPacks marks a runtime that reads extAssetPacks and reports the packs Play's Asset Delivery SDK downloaded in msgAssetPacks.
	featAssetPacks uint64 = 1 << 12
	// featPopupMenu marks a runtime that reads ITEM_POPUP_MENU's fields, shows Android's popup menu and reports EVENT_MENU and EVENT_MENU_CLOSED; without it Go answers the menu closed at once.
	featPopupMenu uint64 = 1 << 13
	// featCommitComposition marks a runtime that reads ITEM_COMMIT_COMPOSITION in mount batches (InputField.commitComposition).
	featCommitComposition uint64 = 1 << 14
	// featSelectionHighlight marks a runtime that reads an input's highlight color after its padding (InputField.configure), apart from its caret color.
	featSelectionHighlight uint64 = 1 << 15
	// featKeyframeFrameRate marks a runtime that reads KeyframeAnimation.FrameRate after the keyframe steps (Keyframes.read) and paces ValueAnimator updates to that rate.
	featKeyframeFrameRate uint64 = 1 << 16
	// featWordBreak marks a runtime that answers textWordBreak with BreakIterator UTF-16 word boundaries.
	featWordBreak uint64 = 1 << 17
	// featImageDecode marks a runtime that reads extImageDecode and answers with msgImageDecodeReply; without it core.DecodeImage and core.ProbeImage return ErrImageDecodeUnsupported.
	featImageDecode uint64 = 1 << 18
	// featDecoders marks a runtime that reads extDecoders and answers with msgDecodersReply; without it core.CanPlayMedia answers MediaMaybe and core.MediaDecoders names nothing.
	featDecoders uint64 = 1 << 19
	// featClearTextSelection marks a runtime that reads ITEM_CLEAR_TEXT_SELECTION in mount batches (NsgoView.clearSelection).
	featClearTextSelection uint64 = 1 << 20
	// featWheelActivation marks a runtime that reads WheelActivation.Source and WheelActivation.MinHorizontalRatio at the end of ViewProps (NsgoView.props, WheelScroll.scroll).
	featWheelActivation uint64 = 1 << 21
	// featMaskImage marks a runtime that reads Effects.Mask after ClipPath in writeDecorWith (NsgoView.readDecor) and masks every decorated view in Box.begin/end.
	featMaskImage uint64 = 1 << 22
	// featModalBackPreview marks a runtime that reads the trailing modal/sheet node ID on ITEM_BACK_PREVIEW and animates modal/sheet predictive back previews (ModalBackPreview).
	featModalBackPreview uint64 = 1 << 23
	// featStyleShadow marks a runtime that reads the offset of the style's shadow and the view's elevation at the end of view styles (NsgoView.style) and draws that shadow itself, where an older one casts it by elevation.
	featStyleShadow uint64 = 1 << 24
	// featKeyframeFill marks a runtime that reads KeyframeAnimation.Fill after the keyframe steps and any frame rate (Keyframes.read).
	featKeyframeFill uint64 = 1 << 25
	// featSoundRegion marks a runtime that reads AudioPlay's offset and loop region after its loop flag (Audio.command); without it a sound plays and loops whole.
	featSoundRegion uint64 = 1 << 26
	// featGPUFrameDone marks a runtime that reads the done token after an extGPUFrame's flags and answers it in msgGPUFrameDone once the GPU has finished the frame, or once the runtime dropped it, so the frame's gpu.FrameFence waits for the GPU; without it Go completes the frame once it is on the pipe.
	featGPUFrameDone uint64 = 1 << 27
	// featClipPath marks a runtime that reads the clip path's flag byte and 12 points after the filter fields (NsgoView.readDecor).
	featClipPath uint64 = 1 << 28
	// featGPUBindGroupSubresource marks a runtime that reads a mip level and an array layer after the texture of each bind group entry in extGPUFrame (GpuView.java); without it a view's device reports no StorageSubresources. The entries carry both whatever the device's OpenGL driver can bind, which the device's ready event tells.
	featGPUBindGroupSubresource uint64 = 1 << 29
	// featSystemProxy marks a runtime that reads extSystemProxy and answers with msgSystemProxyReply; without it package systemproxy connects directly.
	featSystemProxy uint64 = 1 << 30
	// featAudioMicros marks a runtime that reads AudioOpen's and AudioSeek's positions and loop points in microseconds (Audio.command); without it Go rounds them to milliseconds.
	featAudioMicros uint64 = 1 << 31
	// featTextLoupe marks a runtime that reads ITEM_TEXT_LOUPE in mount batches (NsgoView.magnify).
	featTextLoupe uint64 = 1 << 32
	// featCompositionDetail marks a runtime that sends a composition's selection and clauses in EVENT_COMPOSITION_CHANGE's data (ComposingSpans, readComposition); without it only the text comes.
	featCompositionDetail uint64 = 1 << 35
	// featPopupAnchor marks a runtime that reads the size of the frame a menu opens from after ITEM_POPUP_MENU's point (NsgoView.popupMenu); without it the menu drops from the point alone.
	featPopupAnchor uint64 = 1 << 33
	// featLineBreak marks a runtime that reads where a text's lines break at the end of textPrepare (TextCache.prepare); without it they break where Android breaks them.
	featLineBreak uint64 = 1 << 34
	// featLayoutContinue marks a runtime that reads frameContinues for a frame's transition and turns the motion the view is in toward the frame (NsgoView.setFrame); without it the frame ends the motion.
	featLayoutContinue uint64 = 1 << 36
	// featItemMotion marks a runtime that reads the transition at the end of ITEM_INSERT, ITEM_DELETE and ITEM_MATCH (NsgoView.motion); without it Go gives one layout animation for the whole batch (batchAnimation).
	featItemMotion uint64 = 1 << 37
	// featMenuIcons marks a runtime that reads each entry's icon after its flags in ITEM_POPUP_MENU (NsgoView.readMenu); without it a menu shows none.
	featMenuIcons uint64 = 1 << 38
	// featSelectionDetail marks a runtime that sends what each text of a selection area has selected, and where, in EVENT_SELECTION_CHANGE's data (Selection.Report.detail, readSelection); without it only the text and the box of the texts come.
	featSelectionDetail uint64 = 1 << 39
	// featSelectionActions marks a runtime that reads ViewProps.SelectionActions at the end of the view props and offers them in the selection toolbar (Selection.showToolbar), answering with EventSelectionAction.
	featSelectionActions uint64 = 1 << 40
	// featRemovableStorage marks a runtime that reads extRemovableStorage and reports removable storage snapshots in msgRemovableStorage (RemovableStorage.java, removablestorage.go); without it Env.RemovableStorage reports Supported false.
	featRemovableStorage uint64 = 1 << 41
	// featShownText marks a runtime that says in an input's EVENT_CHANGE_TEXT and EVENT_SELECTION_CHANGE what text it showed (InputField.shown, shownTexts) and reads the edit count after ITEM_SELECTION's range; without it an edit made while the app's value was on its way is the field's text.
	featShownText uint64 = 1 << 43
	// featSecureAlertInput marks a runtime that reads bit 2 of an alert field's flags and hides its text (NsgoView.alert); without it Go sends a secure alert without its field, whose text the runtime would show.
	featSecureAlertInput uint64 = 1 << 44
	// featImageSize marks a runtime that reads the size in points a canvas image declares, after the flags of DrawImage, DrawVertices and DrawAtlas when drawImageSized is set in them (CanvasNode.Player.scaleImage); without it the image's pixels and the density its name gives measure it.
	featImageSize uint64 = 1 << 42
	// featViewDragReply marks a runtime that reads extViewDragReply so DragEvent.ACTION_DROP reports whether an accepting target took the view drag (ViewDrag.java, viewdrag.go).
	featViewDragReply uint64 = 1 << 45
	// featDragFiles marks a runtime that reads ViewProps.DragFiles at the end of the view props and drags them out of the app, asks for files the app writes in msgDragFile and reads extDragFileReply (FileDrag.java, filedrag.go).
	featDragFiles uint64 = 1 << 46
	// featProcessServices marks a runtime that reads extNotificationCommand and every notification in extNotification, and reports the network in msgNetwork, with a view attached or without (ProcessServices.java, notifications.go); without it they go in batches and the environment, which need a view.
	featProcessServices uint64 = 1 << 47
	// featProcessRequests marks a runtime that reads extServiceItem for audio, sensors, speech, speaking, permissions, biometrics, pickers, saving, sharing, opening URLs/files, installs, overlay permission and auth sessions, and routes extDiscovery through ProcessServices without an attached view.
	featProcessRequests uint64 = 1 << 48
	// featVerticalText marks a runtime that reads WritingMode at the end of textPrepare (TextCache.prepare) and lays out vertical-rl text (VerticalText.java); without it vertical text falls back to horizontal.
	featVerticalText uint64 = 1 << 49
	// featNativeFocus marks a runtime that reads bit 1 of ItemNative's flags byte for Go NativeFocuser components, reports focus and blur in msgNativeFocus, and reads extNativeFocus for focus replies, FocusNext and FocusPrevious (nativefocus.go, NsgoView.java).
	featNativeFocus uint64 = 1 << 50
	// featImageCache marks a runtime that reads a trailing cache key on ITEM_IMAGE, caches decoded static bitmaps in ImageCache, and reads extImageCacheLimit.
	featImageCache uint64 = 1 << 51

	supportedProtocolFeatures uint64 = featExtendedMessages |
		featBulkTransfer |
		featMultiSurface |
		featGenerationFencing |
		featProcessChannel |
		featNativeCheckpoint |
		featTextBatch |
		featClipboard |
		featAppShortcuts |
		featVideoFrames |
		featInsertText |
		featEditCommand |
		featAssetPacks |
		featPopupMenu |
		featCommitComposition |
		featSelectionHighlight |
		featKeyframeFrameRate |
		featWordBreak |
		featImageDecode |
		featDecoders |
		featClearTextSelection |
		featWheelActivation |
		featMaskImage |
		featModalBackPreview |
		featStyleShadow |
		featKeyframeFill |
		featSoundRegion |
		featGPUFrameDone |
		featClipPath |
		featGPUBindGroupSubresource |
		featSystemProxy |
		featAudioMicros |
		featTextLoupe |
		featCompositionDetail |
		featPopupAnchor |
		featLineBreak |
		featLayoutContinue |
		featItemMotion |
		featMenuIcons |
		featSelectionDetail |
		featSelectionActions |
		featRemovableStorage |
		featShownText |
		featSecureAlertInput |
		featImageSize |
		featViewDragReply |
		featDragFiles |
		featProcessServices |
		featProcessRequests |
		featVerticalText |
		featNativeFocus |
		featImageCache
)

// errIncompatibleProtocol wraps protocol version negotiation failures so callers
// can distinguish a deterministic version mismatch from a transient I/O error.
var errIncompatibleProtocol = errors.New("nsgo: incompatible Android runtime protocol")

// handshakeRequest is the startup greeting Java (NsgoEngine) sends in msgEngineHandshake.
type handshakeRequest struct {
	ProtocolVersion     uint32
	MinSupportedVersion uint32
	EngineID            string
	Features            uint64
}

// handshakeReply is Go's response in extEngineHandshake.
type handshakeReply struct {
	Status              byte
	ProtocolVersion     uint32
	MinSupportedVersion uint32
	NegotiatedVersion   uint32
	EngineID            string
	NegotiatedFeatures  uint64
	Reason              string
}

func writeHandshakeRequest(w *writer, req handshakeRequest) {
	w.u32(req.ProtocolVersion)
	w.u32(req.MinSupportedVersion)
	w.str(req.EngineID)
	w.u64(req.Features)
}

func readHandshakeRequest(r *reader) (handshakeRequest, error) {
	// Minimum size: u32 version + u32 minVersion + u32 engineID len + u64 features = 20 bytes.
	if len(r.buf) < 20 {
		return handshakeRequest{}, fmt.Errorf("%w: truncated engine handshake request (%d bytes)", errIncompatibleProtocol, len(r.buf))
	}
	version := r.u32()
	minVersion := r.u32()
	idLen := int(r.u32())
	if idLen < 0 || len(r.buf) < idLen+8 {
		return handshakeRequest{}, fmt.Errorf("%w: invalid engine handshake engineID length %d", errIncompatibleProtocol, idLen)
	}
	engineID := string(r.buf[:idLen])
	r.buf = r.buf[idLen:]
	features := r.u64()
	return handshakeRequest{
		ProtocolVersion:     version,
		MinSupportedVersion: minVersion,
		EngineID:            engineID,
		Features:            features,
	}, nil
}

func writeHandshakeReply(w *writer, rep handshakeReply) {
	w.byte(rep.Status)
	w.u32(rep.ProtocolVersion)
	w.u32(rep.MinSupportedVersion)
	w.u32(rep.NegotiatedVersion)
	w.str(rep.EngineID)
	w.u64(rep.NegotiatedFeatures)
	w.str(rep.Reason)
}

func readHandshakeReply(r *reader) (handshakeReply, error) {
	// Minimum size: u8 status + 3*u32 versions + u32 idLen + u64 features + u32 reasonLen = 29 bytes.
	if len(r.buf) < 29 {
		return handshakeReply{}, fmt.Errorf("%w: truncated engine handshake reply (%d bytes)", errIncompatibleProtocol, len(r.buf))
	}
	status := r.byte()
	if status != handshakeAccepted && status != handshakeRejected {
		return handshakeReply{}, fmt.Errorf("%w: unknown handshake status %d", errIncompatibleProtocol, status)
	}
	version := r.u32()
	minVersion := r.u32()
	negotiated := r.u32()
	idLen := int(r.u32())
	if idLen < 0 || len(r.buf) < idLen+8+4 {
		return handshakeReply{}, fmt.Errorf("%w: invalid engine handshake reply engineID length %d", errIncompatibleProtocol, idLen)
	}
	engineID := string(r.buf[:idLen])
	r.buf = r.buf[idLen:]
	features := r.u64()
	reasonLen := int(r.u32())
	if reasonLen < 0 || len(r.buf) < reasonLen {
		return handshakeReply{}, fmt.Errorf("%w: invalid engine handshake reply reason length %d", errIncompatibleProtocol, reasonLen)
	}
	reason := string(r.buf[:reasonLen])
	r.buf = r.buf[reasonLen:]
	return handshakeReply{
		Status:              status,
		ProtocolVersion:     version,
		MinSupportedVersion: minVersion,
		NegotiatedVersion:   negotiated,
		EngineID:            engineID,
		NegotiatedFeatures:  features,
		Reason:              reason,
	}, nil
}

// negotiateHandshake validates peer version bounds against local bounds and
// computes the intersected protocol version and feature bitmap.
func negotiateHandshake(localVersion, localMinVersion uint32, localFeatures uint64, req handshakeRequest) (handshakeReply, error) {
	reply := handshakeReply{
		Status:              handshakeRejected,
		ProtocolVersion:     localVersion,
		MinSupportedVersion: localMinVersion,
		EngineID:            req.EngineID,
	}
	if localVersion == 0 || localMinVersion == 0 || localMinVersion > localVersion {
		reply.Reason = fmt.Sprintf("invalid local protocol range v%d..v%d", localMinVersion, localVersion)
		return reply, fmt.Errorf("%w: %s", errIncompatibleProtocol, reply.Reason)
	}
	if req.ProtocolVersion == 0 || req.MinSupportedVersion == 0 || req.MinSupportedVersion > req.ProtocolVersion {
		reply.Reason = fmt.Sprintf("invalid Java runtime protocol range v%d..v%d (Go supports v%d..v%d)",
			req.MinSupportedVersion, req.ProtocolVersion, localMinVersion, localVersion)
		return reply, fmt.Errorf("%w: %s", errIncompatibleProtocol, reply.Reason)
	}
	if req.ProtocolVersion < localMinVersion || localVersion < req.MinSupportedVersion {
		reply.Reason = fmt.Sprintf("Go supports protocol v%d..v%d, but Java runtime supports v%d..v%d; rebuild the Android runtime or update Go",
			localMinVersion, localVersion, req.MinSupportedVersion, req.ProtocolVersion)
		return reply, fmt.Errorf("%w: %s", errIncompatibleProtocol, reply.Reason)
	}
	negotiated := min(localVersion, req.ProtocolVersion)
	features := localFeatures & req.Features
	if negotiated < 2 {
		// Legacy v1 protocol does not negotiate v2 extensions.
		features &^= featMultiSurface | featGenerationFencing | featProcessChannel | featNativeCheckpoint | featTextBatch | featClipboard | featAppShortcuts | featVideoFrames | featInsertText | featEditCommand | featAssetPacks | featPopupMenu | featCommitComposition | featSelectionHighlight | featKeyframeFrameRate | featWordBreak | featImageDecode | featDecoders | featClearTextSelection | featWheelActivation | featMaskImage | featModalBackPreview | featStyleShadow | featKeyframeFill | featSoundRegion | featGPUFrameDone | featClipPath | featGPUBindGroupSubresource | featSystemProxy | featAudioMicros | featTextLoupe | featCompositionDetail | featPopupAnchor | featLineBreak | featLayoutContinue | featItemMotion | featMenuIcons | featSelectionDetail | featSelectionActions | featRemovableStorage | featShownText | featSecureAlertInput | featImageSize | featViewDragReply | featDragFiles | featProcessServices | featProcessRequests | featVerticalText | featNativeFocus | featImageCache
	}
	reply.Status = handshakeAccepted
	reply.NegotiatedVersion = negotiated
	reply.NegotiatedFeatures = features
	return reply, nil
}

// evaluateLegacyPeer decides whether a pre-handshake (v1) Java runtime may
// continue in degraded v1 mode under localMinVersion.
func evaluateLegacyPeer(localVersion, localMinVersion uint32) (uint32, error) {
	if localMinVersion <= 1 {
		return 1, nil
	}
	return 0, fmt.Errorf("%w: legacy Java runtime (v1) is below minimum supported protocol v%d (Go supports v%d..v%d); rebuild the Android runtime",
		errIncompatibleProtocol, localMinVersion, localMinVersion, localVersion)
}

// surfaceFence tracks the live 64-bit attachment generation and detach boundary
// for each surface so late events from superseded generations are dropped.
type surfaceFence struct {
	mu    sync.RWMutex
	state map[uint32]*surfaceGenState
}

type surfaceGenState struct {
	active   uint64
	detached bool
	closed   bool
}

func newSurfaceFence() *surfaceFence {
	return &surfaceFence{state: map[uint32]*surfaceGenState{}}
}

// attach records a new active attachment generation for surface id.
// Returns false if the generation is stale (<= current active generation) or
// the surface was already permanently closed.
func (f *surfaceFence) attach(id uint32, generation uint64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.state[id]
	if st == nil {
		st = &surfaceGenState{}
		f.state[id] = st
	}
	if st.closed {
		return false
	}
	if generation > 0 && st.active > 0 && generation < st.active {
		return false
	}
	st.active = generation
	st.detached = false
	return true
}

// detach marks surface id detached at generation, advancing the fence so any
// event from generation or older is rejected until a newer attach arrives.
func (f *surfaceFence) detach(id uint32, generation uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.state[id]
	if st == nil {
		st = &surfaceGenState{}
		f.state[id] = st
	}
	st.active = max(st.active, generation)
	st.detached = true
}

// end permanently closes a non-primary surface id so no further events pass.
func (f *surfaceFence) end(id uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.state[id]
	if st == nil {
		st = &surfaceGenState{}
		f.state[id] = st
	}
	st.detached = true
	st.closed = true
}

// permits reports whether an event on surface id for nodeID carrying generation
// (0 for legacy untagged peers) belongs to the current live attachment.
func (f *surfaceFence) permits(id uint32, nodeID driver.NodeID, generation uint64) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	st := f.state[id]
	if st == nil {
		// Legacy surface 0 before any explicit attach/detach.
		return id == 0 && generation == 0
	}
	if st.closed {
		return false
	}
	if st.detached && nodeID != 0 {
		return false
	}
	if generation == 0 {
		// Untagged legacy peer event: allowed while attached (or node-less control event).
		return true
	}
	if st.detached {
		// Node-less control events while detached are allowed only if not from an older generation.
		return generation >= st.active
	}
	return st.active == 0 || generation == st.active
}

// activeGeneration returns the current generation recorded for surface id.
func (f *surfaceFence) activeGeneration(id uint32) uint64 {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if st := f.state[id]; st != nil {
		return st.active
	}
	return 0
}
