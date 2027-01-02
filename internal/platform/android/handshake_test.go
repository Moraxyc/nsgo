package android

import (
	"encoding/hex"
	"errors"
	"io/fs"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestJavaHandshakeConstantsMatchGo enforces exact wire parity between handshake.go,
// protocol.go, android.go, and Protocol.java for protocol versions, feature bits,
// surface client base ID, and handshake message kinds.
func TestJavaHandshakeConstantsMatchGo(t *testing.T) {
	testhost.RequireSource(t)
	javaSrc, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"))
	if err != nil {
		t.Fatal(err)
	}
	java := string(javaSrc)

	checkInt := func(name string, want uint32) {
		t.Helper()
		re := regexp.MustCompile(`static final int ` + name + ` = (0x[0-9a-fA-F]+|\d+);`)
		m := re.FindStringSubmatch(java)
		if m == nil {
			t.Fatalf("Protocol.java missing int constant %s", name)
		}
		got, err := strconv.ParseUint(m[1], 0, 32)
		if err != nil || uint32(got) != want {
			t.Errorf("Protocol.java %s = %q, want %d", name, m[1], want)
		}
	}
	checkInt("PROTOCOL_VERSION", protocolVersion)
	checkInt("PROTOCOL_MIN_VERSION", protocolMinVersion)
	checkInt("HANDSHAKE_ACCEPTED", uint32(handshakeAccepted))
	checkInt("HANDSHAKE_REJECTED", uint32(handshakeRejected))
	checkInt("SURFACE_CLIENT_BASE", surfaceClientBase)
	checkInt("SURFACE_ATTACH", surfaceAttach)
	checkInt("ENGINE_HANDSHAKE", 48)
	checkInt("EXT_ENGINE_HANDSHAKE", 21)
	checkInt("TEXT_BATCH", uint32(textBatch))
	checkInt("TEXT_WORD_BREAK", uint32(textWordBreak))

	checkBit := func(name string, want uint64) {
		t.Helper()
		re := regexp.MustCompile(`static final long ` + name + ` = 1L << (\d+);`)
		m := re.FindStringSubmatch(java)
		if m == nil {
			t.Fatalf("Protocol.java missing long bit constant %s", name)
		}
		shift, _ := strconv.Atoi(m[1])
		if uint64(1)<<shift != want {
			t.Errorf("Protocol.java %s = 1<<%d, want %d", name, shift, want)
		}
	}
	checkBit("FEAT_EXTENDED_MESSAGES", featExtendedMessages)
	checkBit("FEAT_BULK_TRANSFER", featBulkTransfer)
	checkBit("FEAT_MULTI_SURFACE", featMultiSurface)
	checkBit("FEAT_GENERATION_FENCING", featGenerationFencing)
	checkBit("FEAT_PROCESS_CHANNEL", featProcessChannel)
	checkBit("FEAT_NATIVE_CHECKPOINT", featNativeCheckpoint)
	checkBit("FEAT_TEXT_BATCH", featTextBatch)
	checkBit("FEAT_CLIPBOARD", featClipboard)
	checkBit("FEAT_APP_SHORTCUTS", featAppShortcuts)
	checkInt("CLIPBOARD_SET", uint32(clipboardSet))
	checkInt("CLIPBOARD_CLEAR", uint32(clipboardClear))
	checkBit("FEAT_VIDEO_FRAMES", featVideoFrames)
	checkBit("FEAT_INSERT_TEXT", featInsertText)
	checkBit("FEAT_EDIT_COMMAND", featEditCommand)
	checkBit("FEAT_ASSET_PACKS", featAssetPacks)
	checkBit("FEAT_COMMIT_COMPOSITION", featCommitComposition)
	checkBit("FEAT_SELECTION_HIGHLIGHT", featSelectionHighlight)
	checkBit("FEAT_KEYFRAME_FRAME_RATE", featKeyframeFrameRate)
	checkBit("FEAT_WORD_BREAK", featWordBreak)
	checkBit("FEAT_IMAGE_DECODE", featImageDecode)
	checkBit("FEAT_DECODERS", featDecoders)
	checkBit("FEAT_CLEAR_TEXT_SELECTION", featClearTextSelection)
	checkBit("FEAT_WHEEL_ACTIVATION", featWheelActivation)
	checkBit("FEAT_MASK_IMAGE", featMaskImage)
	checkBit("FEAT_STYLE_SHADOW", featStyleShadow)
	checkBit("FEAT_MODAL_BACK_PREVIEW", featModalBackPreview)
	checkBit("FEAT_KEYFRAME_FILL", featKeyframeFill)
	checkBit("FEAT_SOUND_REGION", featSoundRegion)
	checkBit("FEAT_GPU_FRAME_DONE", featGPUFrameDone)
	checkBit("FEAT_CLIP_PATH", featClipPath)
	checkBit("FEAT_GPU_BIND_GROUP_SUBRESOURCE", featGPUBindGroupSubresource)
	checkBit("FEAT_SYSTEM_PROXY", featSystemProxy)
	checkBit("FEAT_AUDIO_MICROS", featAudioMicros)
	checkBit("FEAT_TEXT_LOUPE", featTextLoupe)
	checkBit("FEAT_COMPOSITION_DETAIL", featCompositionDetail)
	checkBit("FEAT_POPUP_ANCHOR", featPopupAnchor)
	checkBit("FEAT_LINE_BREAK", featLineBreak)
	checkBit("FEAT_LAYOUT_CONTINUE", featLayoutContinue)
	checkBit("FEAT_ITEM_MOTION", featItemMotion)
	checkBit("FEAT_MENU_ICONS", featMenuIcons)
	checkBit("FEAT_SELECTION_DETAIL", featSelectionDetail)
	checkBit("FEAT_SELECTION_ACTIONS", featSelectionActions)
	checkInt("EVENT_TEXT_COMMAND", uint32(driver.EventTextCommand))
	checkInt("EVENT_SELECTION_ACTION", uint32(driver.EventSelectionAction))
	checkBit("FEAT_REMOVABLE_STORAGE", featRemovableStorage)
	checkInt("REMOVABLE_STORAGE_STOP", removableStorageStop)
	checkInt("REMOVABLE_STORAGE_WATCH", removableStorageWatch)
	checkInt("LINE_BREAK_SPACES", uint32(driver.LineBreakSpaces))
	checkInt("LINE_BREAK_ANYWHERE", uint32(driver.LineBreakAnywhere))
	checkBit("FEAT_SHOWN_TEXT", featShownText)
	checkBit("FEAT_SECURE_ALERT_INPUT", featSecureAlertInput)
	checkBit("FEAT_IMAGE_SIZE", featImageSize)
	checkBit("FEAT_VIEW_DRAG_REPLY", featViewDragReply)
	checkBit("FEAT_DRAG_FILES", featDragFiles)
	checkBit("FEAT_PROCESS_SERVICES", featProcessServices)
	checkBit("FEAT_PROCESS_REQUESTS", featProcessRequests)
	checkInt("EXT_SERVICE_ITEM", 38)
	checkBit("FEAT_VERTICAL_TEXT", featVerticalText)
	checkBit("FEAT_IMAGE_CACHE", featImageCache)
	checkInt("WRITING_MODE_VERTICAL_RL", uint32(driver.WritingModeVerticalRL))
	checkBit("FEAT_NATIVE_FOCUS", featNativeFocus)
	checkInt("EXT_NATIVE_FOCUS", 40)
	checkInt("NATIVE_FOCUS_FOCUS", nativeFocusFocus)
	checkInt("NATIVE_FOCUS_BLUR", nativeFocusBlur)
	checkInt("NATIVE_FOCUS_REPLY", nativeFocusReply)
	checkInt("NATIVE_FOCUS_NEXT", nativeFocusNext)
	checkInt("NATIVE_FOCUS_PREVIOUS", nativeFocusPrevious)
	checkInt("NATIVE_FOCUS_PROGRAMMATIC", uint32(driver.NativeFocusProgrammatic))
	checkInt("NATIVE_FOCUS_FORWARD", uint32(driver.NativeFocusForward))
	checkInt("NATIVE_FOCUS_BACKWARD", uint32(driver.NativeFocusBackward))
	checkInt("NOTIFICATION_PERMISSION", uint32(notificationPermission))
	checkInt("NOTIFICATION_ASK", uint32(notificationAsk))
	checkInt("NOTIFICATION_CLOSE", uint32(notificationClose))
	checkInt("NOTIFICATION_BADGE", uint32(notificationBadge))
	checkInt("DRAG_OPERATION_NONE", driver.DragOperationNone)
	checkInt("DRAG_OPERATION_COPY", driver.DragOperationCopy)
	checkInt("DRAG_FILE_BEGIN", dragFileBegin)
	checkInt("DRAG_FILE_LOAD", dragFileLoad)
	checkInt("DRAG_FILE_CANCEL", dragFileCancel)
	checkInt("DRAG_FILE_FORGET", dragFileForget)
	checkInt("VIEW_DRAG_CANCEL", uint32(driver.ViewDragCancel))
	checkInt("VIEW_DRAG_FORBIDDEN", uint32(driver.ViewDragForbidden))
	checkInt("VIEW_DRAG_ACCEPT", uint32(driver.ViewDragAccept))
	checkInt("DRAW_IMAGE_NEAREST", drawImageNearest)
	checkInt("DRAW_IMAGE_TINTED", drawImageTinted)
	checkInt("DRAW_IMAGE_SIZED", drawImageSized)
	checkInt("ASSET_PACKS_WATCH", assetPacksWatch)
	checkInt("ASSET_PACKS_FETCH", assetPacksFetch)
}

// TestFeatureBitsAreDistinct holds every feature of handshake.go and Protocol.java to a bit of its own, which the supported list holds: two features on one bit would have Go write fields the other end does not read.
func TestFeatureBitsAreDistinct(t *testing.T) {
	testhost.RequireSource(t)
	for _, c := range []struct{ file, bit, supported string }{
		{"handshake.go", `(?m)^\s*(feat\w+) +uint64 = 1 << (\d+)$`, `(?s)supportedProtocolFeatures uint64 = (.*?)\n\)`},
		{filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"), `(FEAT_\w+) = 1L << (\d+);`, `(?s)SUPPORTED_FEATURES = (.*?);`},
	} {
		src, err := os.ReadFile(c.file)
		if err != nil {
			t.Fatal(err)
		}
		list := regexp.MustCompile(c.supported).FindSubmatch(src)
		if list == nil {
			t.Fatalf("%s has no list of supported features", c.file)
		}
		supported := map[string]bool{}
		for _, name := range regexp.MustCompile(`\w+`).FindAllString(string(list[1]), -1) {
			supported[name] = true
		}
		taken := map[string]string{}
		for _, m := range regexp.MustCompile(c.bit).FindAllStringSubmatch(string(src), -1) {
			if other := taken[m[2]]; other != "" {
				t.Errorf("%s: %s and %s are both bit %s", c.file, other, m[1], m[2])
			}
			taken[m[2]] = m[1]
			if !supported[m[1]] {
				t.Errorf("%s: %s is not in the supported features", c.file, m[1])
			}
		}
		if len(taken) != len(supported) || len(taken) != bits.OnesCount64(supportedProtocolFeatures) {
			t.Errorf("%s: %d features, %d supported, of %d bits", c.file, len(taken), len(supported), bits.OnesCount64(supportedProtocolFeatures))
		}
	}
}

// TestHandshakeCompatibilityMatrix verifies protocol negotiation across matching peers,
// feature intersection, older-peer v1 degradation, incompatible version rejection,
// and malformed/truncated wire frames (#3810).
func TestHandshakeCompatibilityMatrix(t *testing.T) {
	t.Run("matching_v2_roundtrip", func(t *testing.T) {
		req := handshakeRequest{
			ProtocolVersion:     2,
			MinSupportedVersion: 1,
			EngineID:            "engine-uuid-1",
			Features:            supportedProtocolFeatures | (1 << 55), // extra future bit
		}
		var w writer
		writeHandshakeRequest(&w, req)
		decodedReq, err := readHandshakeRequest(&reader{buf: w.buf})
		if err != nil {
			t.Fatalf("readHandshakeRequest: %v", err)
		}
		if decodedReq != req {
			t.Fatalf("decoded request = %+v, want %+v", decodedReq, req)
		}

		rep, err := negotiateHandshake(2, 1, supportedProtocolFeatures, decodedReq)
		if err != nil {
			t.Fatalf("negotiateHandshake: %v", err)
		}
		if rep.Status != handshakeAccepted || rep.NegotiatedVersion != 2 || rep.NegotiatedFeatures != supportedProtocolFeatures || rep.EngineID != req.EngineID {
			t.Fatalf("unexpected accepted reply: %+v", rep)
		}

		var rw writer
		writeHandshakeReply(&rw, rep)
		decodedRep, err := readHandshakeReply(&reader{buf: rw.buf})
		if err != nil {
			t.Fatalf("readHandshakeReply: %v", err)
		}
		if decodedRep != rep {
			t.Fatalf("decoded reply = %+v, want %+v", decodedRep, rep)
		}
	})

	t.Run("partial_feature_intersection", func(t *testing.T) {
		peerFeats := featExtendedMessages | featBulkTransfer | featMultiSurface
		rep, err := negotiateHandshake(2, 1, supportedProtocolFeatures, handshakeRequest{
			ProtocolVersion:     2,
			MinSupportedVersion: 1,
			EngineID:            "eng-partial",
			Features:            peerFeats,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.NegotiatedFeatures != peerFeats {
			t.Fatalf("negotiated features = %#x, want %#x", rep.NegotiatedFeatures, peerFeats)
		}
	})

	t.Run("old_peer_v1_degrades_v2_features", func(t *testing.T) {
		rep, err := negotiateHandshake(2, 1, supportedProtocolFeatures, handshakeRequest{
			ProtocolVersion:     1,
			MinSupportedVersion: 1,
			EngineID:            "eng-v1",
			Features:            supportedProtocolFeatures,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.NegotiatedVersion != 1 {
			t.Fatalf("negotiated version = %d, want 1", rep.NegotiatedVersion)
		}
		want := featExtendedMessages | featBulkTransfer
		if rep.NegotiatedFeatures != want {
			t.Fatalf("v1 negotiated features = %#x, want %#x", rep.NegotiatedFeatures, want)
		}
	})

	t.Run("legacy_pre_handshake_peer_degradation_and_strict_rejection", func(t *testing.T) {
		ver, err := evaluateLegacyPeer(2, 1)
		if err != nil || ver != 1 {
			t.Fatalf("evaluateLegacyPeer(2, 1) = (%d, %v), want (1, nil)", ver, err)
		}
		if _, err := evaluateLegacyPeer(2, 2); !errors.Is(err, errIncompatibleProtocol) || !strings.Contains(err.Error(), "legacy Java runtime (v1)") {
			t.Fatalf("evaluateLegacyPeer(2, 2) = %v, want errIncompatibleProtocol with diagnostic", err)
		}
	})

	t.Run("incompatible_version_ranges_rejected", func(t *testing.T) {
		cases := []struct {
			name             string
			goVer, goMin     uint32
			javaVer, javaMin uint32
		}{
			{"java_too_old", 3, 2, 1, 1},
			{"go_too_old", 2, 1, 4, 3},
			{"zero_peer_version", 2, 1, 0, 0},
			{"inverted_peer_range", 2, 1, 1, 2},
			{"inverted_local_range", 1, 2, 2, 1},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rep, err := negotiateHandshake(tc.goVer, tc.goMin, supportedProtocolFeatures, handshakeRequest{
					ProtocolVersion:     tc.javaVer,
					MinSupportedVersion: tc.javaMin,
					EngineID:            "eng-bad",
					Features:            supportedProtocolFeatures,
				})
				if !errors.Is(err, errIncompatibleProtocol) {
					t.Fatalf("expected errIncompatibleProtocol, got %v", err)
				}
				if rep.Status != handshakeRejected || rep.Reason == "" {
					t.Fatalf("expected rejected reply with reason, got %+v", rep)
				}
			})
		}
	})

	t.Run("malformed_frames_rejected", func(t *testing.T) {
		if _, err := readHandshakeRequest(&reader{buf: []byte{0, 0, 0, 2}}); !errors.Is(err, errIncompatibleProtocol) {
			t.Fatalf("truncated request error = %v", err)
		}
		if _, err := readHandshakeReply(&reader{buf: []byte{0, 0, 0, 2}}); !errors.Is(err, errIncompatibleProtocol) {
			t.Fatalf("truncated reply error = %v", err)
		}
		var badStatus writer
		badStatus.byte(9)
		for range 7 {
			badStatus.u32(0)
		}
		if _, err := readHandshakeReply(&reader{buf: badStatus.buf}); !errors.Is(err, errIncompatibleProtocol) {
			t.Fatalf("unknown reply status error = %v", err)
		}
	})
}

// TestSurfaceGenerationFenceAndEventTagging verifies 64-bit generation fencing across
// detach, view replacement, multi-surface isolation, and concurrent access under -race.
func TestSurfaceGenerationFenceAndEventTagging(t *testing.T) {
	// Verify readEvent handles both untagged legacy events and tagged v2 events.
	legacy := encodeTestEvent(0, byte(driver.EventError), 7, "msg", 0, nil, "")
	from, ev, _, gen := readEvent(&reader{buf: legacy}, nil)
	if from != 0 || ev.ID != 7 || gen != 0 {
		t.Fatalf("legacy event decoded as from=%d id=%d gen=%d", from, ev.ID, gen)
	}
	var tagged writer
	tagged.buf = append(tagged.buf, legacy...)
	tagged.u64(0x1122334455667788)
	from, ev, _, gen = readEvent(&reader{buf: tagged.buf}, nil)
	if from != 0 || ev.ID != 7 || gen != 0x1122334455667788 {
		t.Fatalf("tagged event decoded as from=%d id=%d gen=%#x", from, ev.ID, gen)
	}

	// Surface lifecycle fencing: detach -> stale drop -> reattach -> multi-surface isolation.
	f := newSurfaceFence()
	if !f.attach(0, 1) {
		t.Fatal("initial attach failed")
	}
	if !f.permits(0, 5, 1) {
		t.Fatal("active generation event rejected")
	}
	f.detach(0, 2)
	if f.permits(0, 5, 1) || f.permits(0, 5, 2) {
		t.Fatal("widget event passed while surface 0 detached")
	}
	// Stale attach generation (< 2) must be ignored.
	if f.attach(0, 1) {
		t.Fatal("stale attach generation 1 accepted after detach generation 2")
	}
	// Brand-new replacement view attaches at generation 3.
	if !f.attach(0, 3) {
		t.Fatal("replacement view attach failed")
	}
	if f.permits(0, 5, 1) || f.permits(0, 5, 2) {
		t.Fatal("superseded generation event leaked into generation 3")
	}
	if !f.permits(0, 5, 3) {
		t.Fatal("generation 3 event rejected")
	}

	// Second independent surface B lives independently of surface 0.
	surfaceB := surfaceClientBase
	if !f.attach(surfaceB, 1) {
		t.Fatal("surface B attach failed")
	}
	f.detach(0, 4)
	if !f.permits(surfaceB, 9, 1) {
		t.Fatal("detaching surface 0 blocked surface B")
	}
	f.end(surfaceB)
	if f.permits(surfaceB, 9, 1) || f.attach(surfaceB, 2) {
		t.Fatal("ended surface B accepted events or reattach")
	}
	if !f.attach(0, 5) || !f.permits(0, 5, 5) {
		t.Fatal("ending surface B broke surface 0 reattach")
	}

	// Concurrent stress under -race.
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			sid := surfaceClientBase + 100 + uint32(g)
			for step := uint64(1); step <= 50; step += 2 {
				f.attach(sid, step)
				_ = f.permits(sid, 1, step)
				_ = f.permits(sid, 1, step-1)
				f.detach(sid, step+1)
				_ = f.permits(sid, 1, step)
			}
			f.end(sid)
		})
	}
	wg.Wait()
}

// TestWebConfigCheckpointWireEncoding verifies writeWebConfigWith appends the
// checkpoint opt-in byte only when featNativeCheckpoint is negotiated.
func TestWebConfigCheckpointWireEncoding(t *testing.T) {
	cfg := &driver.WebConfig{
		Source:        driver.WebSource{Src: "https://example.com"},
		PreserveState: true,
	}
	var legacy, v2 writer
	writeWebConfigWith(&legacy, cfg, false)
	writeWebConfigWith(&v2, cfg, true)
	if len(v2.buf) != len(legacy.buf)+1 {
		t.Fatalf("v2 length = %d, want legacy (%d) + 1", len(v2.buf), len(legacy.buf))
	}
	if v2.buf[len(v2.buf)-1] != 1 {
		t.Fatalf("checkpoint flag byte = %d, want 1", v2.buf[len(v2.buf)-1])
	}
	cfg.PreserveState = false
	var v2Off writer
	writeWebConfigWith(&v2Off, cfg, true)
	if v2Off.buf[len(v2Off.buf)-1] != 0 {
		t.Fatalf("checkpoint opt-out flag byte = %d, want 0", v2Off.buf[len(v2Off.buf)-1])
	}
	cfg.Inspectable = true
	var inspectable writer
	writeWebConfigWith(&inspectable, cfg, true)
	if got := inspectable.buf[len(inspectable.buf)-1]; got != 2 {
		t.Fatalf("inspectable flag byte = %d, want 2", got)
	}
	cfg.Inspectable, cfg.DownloadStart = false, true
	var downloadStart writer
	writeWebConfigWith(&downloadStart, cfg, true)
	if got := downloadStart.buf[len(downloadStart.buf)-1]; got != 4 {
		t.Fatalf("download start flag byte = %d, want 4", got)
	}
}

// TestAndroidHandshakeAndMultiSurfaceLifecycle compiles and runs the real
// NsgoEngine, Protocol, ViewAttachment, TextCache, and NativeStateStore on the JVM
// to verify handshake negotiation/rejection, WeakReference GC of detached views,
// and multi-surface routing/isolation/replacement (#3762, #3807, #3808, #3810).
func TestAndroidHandshakeAndMultiSurfaceLifecycle(t *testing.T) {
	javac, java := androidJDK(t)
	classes := t.TempDir()
	args := []string{
		"-d", classes,
		"java/dev/oneo/nsgo/Protocol.java",
		"java/dev/oneo/nsgo/NsgoBillingBridge.java",
		"java/dev/oneo/nsgo/NsgoGoogleSignInBridge.java",
		"java/dev/oneo/nsgo/NsgoEngine.java",
		"java/dev/oneo/nsgo/TextCache.java",
		"java/dev/oneo/nsgo/WordBreak.java",
		"java/dev/oneo/nsgo/ViewAttachment.java",
		"java/dev/oneo/nsgo/NativeStateStore.java",
		"java/dev/oneo/nsgo/PermissionPrompts.java",
		"java/dev/oneo/nsgo/Permissions.java",
		"java/dev/oneo/nsgo/ProcessServices.java",
	}
	if err := filepath.WalkDir("testdata/pipe", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".java") {
			args = append(args, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), javac, args...).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(t.Context(), java, "-Xmx64m", "-cp", classes, "dev.oneo.nsgo.MultiSurfaceLifecycleCheck").CombinedOutput()
	if err != nil {
		t.Fatalf("MultiSurfaceLifecycleCheck: %v\n%s", err, out)
	}
	// Protocol.notificationAnswer, as Go reads it.
	_, line, _ := strings.Cut(string(out), "answer ")
	answer, err := hex.DecodeString(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("%v in %q", err, out)
	}
	r := reader{buf: answer}
	surface, ev, _, generation := readEvent(&r, nil)
	if surface != 7 || ev.Kind != driver.EventNotification || ev.ID != 0 || ev.Count != 8 || ev.Index != 2 || !ev.Finished || generation != 0 || len(r.buf) != 0 {
		t.Errorf("a notification's answer reads as surface %d, generation %d, %+v with %d bytes left", surface, generation, ev, len(r.buf))
	}
}

// TestAndroidWebAndVideoCheckpointRestore compiles and runs the real WebNode,
// VideoNode, and NativeStateStore on the JVM to verify opt-in checkpoint/restore,
// incognito/form-state opt-out policies, source-change invalidation, and failure fallback (#3809).
func TestAndroidWebAndVideoCheckpointRestore(t *testing.T) {
	t.Run("webview", func(t *testing.T) {
		runJavaAlgorithm(t, "weberror", "WebCheckpointCheck", nil,
			"WebNode", "WebMedia", "WebDownload", "Protocol", "NativeStateStore")
	})
	t.Run("video", func(t *testing.T) {
		runJavaAlgorithm(t, "videoalpha", "VideoCheckpointCheck", nil,
			"Protocol", "VideoNode", "VideoPlayer", "NativeStateStore")
	})
}

// TestClipboardPayload pins extClipboard's layout, which NsgoView reads: the operation, the flags with sensitive as bit 0 and HTML as bit 1, the text, and the HTML.
func TestClipboardPayload(t *testing.T) {
	var w writer
	writeClipboard(&w, clipboardSet, "s3cret", "", true)
	r := reader{buf: w.buf}
	if op, flags, text := r.byte(), r.byte(), r.str(); op != clipboardSet || flags != 1 || text != "s3cret" || len(r.buf) != 0 {
		t.Errorf("payload = op %d flags %d text %q, %d bytes left", op, flags, text, len(r.buf))
	}
	w = writer{}
	writeClipboard(&w, clipboardSet, "bold", "<b>bold</b>", false)
	r = reader{buf: w.buf}
	if op, flags, text, html := r.byte(), r.byte(), r.str(), r.str(); op != clipboardSet || flags != 2 || text != "bold" || html != "<b>bold</b>" || len(r.buf) != 0 {
		t.Errorf("payload = op %d flags %d text %q html %q, %d bytes left", op, flags, text, html, len(r.buf))
	}
}
