//go:build linux && !android

package linux

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Transfer functions of color-management-v1.xml, whose version 1 tells each output's HDR state and luminances.
const (
	wpCMTFExtLinear uint32 = 5
	wpCMTFST2084PQ  uint32 = 11
	wpCMTFHLG       uint32 = 13
)

type displayHDRInfo struct {
	hdr           bool
	supported     bool
	headroom      float32
	sdrWhiteLevel float32
	maxLuminance  float32
}

var wlColorMgmt struct {
	manager        *wlInterface
	output         *wlInterface
	imageDesc      *wlInterface
	imageDescInfo  *wlInterface
	registryEvents [2]uintptr
	managerEvents  [5]uintptr
	outputEvents   [1]uintptr
	descEvents     [2]uintptr
	infoEvents     [11]uintptr

	getMonitorType func() uintptr
	getWLOutput    func(uintptr) uintptr
}

var waylandColorMgmtOnce sync.Once
var waylandColorMgmtReady bool

func bindWaylandColorMgmt() bool {
	waylandColorMgmtOnce.Do(func() { waylandColorMgmtReady = loadWaylandColorMgmt() })
	return waylandColorMgmtReady
}

func loadWaylandColorMgmt() bool {
	if !bindWaylandClient() {
		return false
	}
	for name, fn := range map[string]any{
		"gdk_wayland_monitor_get_type":      &wlColorMgmt.getMonitorType,
		"gdk_wayland_monitor_get_wl_output": &wlColorMgmt.getWLOutput,
	} {
		sym, err := purego.Dlsym(gtkLib, name)
		if err != nil {
			return false
		}
		purego.RegisterFunc(fn, sym)
	}
	outputAddr, err := purego.Dlsym(wlClient.lib, "wl_output_interface")
	if err != nil {
		return false
	}
	wlOutput := (*wlInterface)(cPointer(outputAddr))

	wlColorMgmt.imageDescInfo = newWLInterface("wp_image_description_info_v1", 1,
		nil,
		[]wlMessage{
			newWLMessage("done", ""),
			newWLMessage("icc_file", "hu", nil, nil),
			newWLMessage("primaries", "iiiiiiii", nil, nil, nil, nil, nil, nil, nil, nil),
			newWLMessage("primaries_named", "u", nil),
			newWLMessage("tf_power", "u", nil),
			newWLMessage("tf_named", "u", nil),
			newWLMessage("luminances", "uuu", nil, nil, nil),
			newWLMessage("target_primaries", "iiiiiiii", nil, nil, nil, nil, nil, nil, nil, nil),
			newWLMessage("target_luminance", "uu", nil, nil),
			newWLMessage("target_max_cll", "u", nil),
			newWLMessage("target_max_fall", "u", nil),
		})
	wlColorMgmt.imageDesc = newWLInterface("wp_image_description_v1", 1,
		[]wlMessage{
			newWLMessage("destroy", ""),
			newWLMessage("get_information", "n", wlColorMgmt.imageDescInfo),
		},
		[]wlMessage{
			newWLMessage("failed", "us", nil, nil),
			newWLMessage("ready", "u", nil),
		})
	wlColorMgmt.output = newWLInterface("wp_color_management_output_v1", 1,
		[]wlMessage{
			newWLMessage("destroy", ""),
			newWLMessage("get_image_description", "n", wlColorMgmt.imageDesc),
		},
		[]wlMessage{
			newWLMessage("image_description_changed", ""),
		})
	// The manager has more requests, for surfaces and for descriptions of a client's own, which NSGo does not call.
	wlColorMgmt.manager = newWLInterface("wp_color_manager_v1", 1,
		[]wlMessage{
			newWLMessage("destroy", ""),
			newWLMessage("get_output", "no", wlColorMgmt.output, wlOutput),
		},
		[]wlMessage{
			newWLMessage("supported_intent", "u", nil),
			newWLMessage("supported_feature", "u", nil),
			newWLMessage("supported_tf_named", "u", nil),
			newWLMessage("supported_primaries_named", "u", nil),
			newWLMessage("done", ""),
		})

	wlColorMgmt.registryEvents = [2]uintptr{newCallback(wlCMGlobal), newCallback(wlCMGlobalRemoved)}
	wlColorMgmt.managerEvents = [5]uintptr{
		newCallback(wlCMIgnoredU),
		newCallback(wlCMIgnoredU),
		newCallback(wlCMIgnoredU),
		newCallback(wlCMIgnoredU),
		newCallback(wlCMManagerDone),
	}
	wlColorMgmt.outputEvents = [1]uintptr{newCallback(wlCMOutputChanged)}
	wlColorMgmt.descEvents = [2]uintptr{newCallback(wlCMDescFailed), newCallback(wlCMDescReady)}
	wlColorMgmt.infoEvents = [11]uintptr{
		newCallback(wlCMInfoDone),
		newCallback(wlCMInfoIgnoredHU),
		newCallback(wlCMInfoIgnored8I),
		newCallback(wlCMInfoPrimariesNamed),
		newCallback(wlCMInfoIgnoredU),
		newCallback(wlCMInfoTFNamed),
		newCallback(wlCMInfoLuminances),
		newCallback(wlCMInfoIgnored8I),
		newCallback(wlCMInfoTargetLuminance),
		newCallback(wlCMInfoIgnoredU),
		newCallback(wlCMInfoIgnoredU),
	}
	return true
}

type wlColorServer struct {
	display, queue, registry, manager uintptr
	global                            uint32
	done                              bool
	outputs                           map[uintptr]uintptr // wl_output -> wp_color_management_output_v1
}

type wlDescWait struct {
	ready, failed bool
}

type wlInfoWait struct {
	done           bool
	tfNamed        uint32
	primariesNamed uint32
	refLum         uint32
	maxLum         uint32
	targetMaxLum   uint32
}

var (
	wlCMServer     *wlColorServer
	wlCMChecked    bool
	wlCMRegistries = map[uintptr]*wlColorServer{}
	wlCMManagers   = map[uintptr]*wlColorServer{}
	wlCMOutputs    = map[uintptr]*wlColorServer{}
	wlCMDescs      = map[uintptr]*wlDescWait{}
	wlCMInfos      = map[uintptr]*wlInfoWait{}
	wlCMDirty      bool
)

func ensureWaylandColorServer() *wlColorServer {
	if wlCMChecked {
		return wlCMServer
	}
	wlCMChecked = true
	gdk := gdkDisplayGetDefault()
	if gdk == 0 || !bindWaylandColorMgmt() || gTypeIsA(gdk, wlClient.getDisplayType()) == 0 {
		return nil
	}
	if waylandGlobalVersion(ProtoWPColorManager) < MinVersionWPColorManager {
		return nil
	}
	s := &wlColorServer{
		display: wlClient.getDisplay(gdk),
		outputs: map[uintptr]uintptr{},
	}
	s.queue = wlClient.createQueue(s.display)
	if s.queue == 0 {
		return nil
	}
	s.registry = wlClient.marshal(s.display, 1, wlClient.registry, 1, 0, unsafe.SliceData([]uintptr{0}))
	if s.registry == 0 {
		wlClient.destroyQueue(s.queue)
		return nil
	}
	wlClient.setQueue(s.registry, s.queue)
	wlCMRegistries[s.registry] = s
	if wlClient.addListener(s.registry, &wlColorMgmt.registryEvents[0], 0) != 0 ||
		wlClient.roundtrip(s.display, s.queue) < 0 || s.manager == 0 ||
		wlClient.roundtrip(s.display, s.queue) < 0 {
		delete(wlCMRegistries, s.registry)
		if s.manager != 0 {
			delete(wlCMManagers, s.manager)
			wlClient.destroy(s.manager)
		}
		wlClient.destroy(s.registry)
		wlClient.destroyQueue(s.queue)
		return nil
	}
	wlCMServer = s
	pollWaylandQueuesForHost()
	return s
}

func wlCMGlobal(_, registry uintptr, name uint32, iface *byte, version uint32) {
	s := wlCMRegistries[registry]
	if s == nil || s.manager != 0 || goString(uintptr(unsafe.Pointer(iface))) != ProtoWPColorManager || version < MinVersionWPColorManager {
		return
	}
	args := []uintptr{uintptr(name), uintptr(unsafe.Pointer(wlColorMgmt.manager.name)), 1, 0}
	s.manager = wlClient.marshal(registry, 0, wlColorMgmt.manager, 1, 0, unsafe.SliceData(args))
	if s.manager == 0 {
		return
	}
	s.global = name
	wlCMManagers[s.manager] = s
	wlClient.addListener(s.manager, &wlColorMgmt.managerEvents[0], 0)
}

func wlCMGlobalRemoved(_, registry uintptr, name uint32) {
	if s := wlCMRegistries[registry]; s != nil && s.global == name {
		s.manager = 0
	}
}

func wlCMIgnoredU(_, _ uintptr, _ uint32) {}

func wlCMManagerDone(_, manager uintptr) {
	if s := wlCMManagers[manager]; s != nil {
		s.done = true
	}
}

func wlCMOutputChanged(_, output uintptr) {
	if wlCMOutputs[output] != nil {
		wlCMDirty = true
	}
}

func wlCMDescFailed(_, desc uintptr, _ uint32, _ *byte) {
	if w := wlCMDescs[desc]; w != nil {
		w.failed = true
	}
}

func wlCMDescReady(_, desc uintptr, _ uint32) {
	if w := wlCMDescs[desc]; w != nil {
		w.ready = true
	}
}

func wlCMInfoDone(_, info uintptr) {
	if w := wlCMInfos[info]; w != nil {
		w.done = true
	}
}

func wlCMInfoIgnoredHU(_, _ uintptr, _ int32, _ uint32)            {}
func wlCMInfoIgnored8I(_, _ uintptr, _, _, _, _, _, _, _, _ int32) {}
func wlCMInfoIgnoredU(_, _ uintptr, _ uint32)                      {}
func wlCMInfoPrimariesNamed(_, info uintptr, p uint32) {
	if w := wlCMInfos[info]; w != nil {
		w.primariesNamed = p
	}
}
func wlCMInfoTFNamed(_, info uintptr, tf uint32) {
	if w := wlCMInfos[info]; w != nil {
		w.tfNamed = tf
	}
}
func wlCMInfoLuminances(_, info uintptr, _ uint32, maxLum, refLum uint32) {
	if w := wlCMInfos[info]; w != nil {
		w.maxLum = maxLum
		w.refLum = refLum
	}
}
func wlCMInfoTargetLuminance(_, info uintptr, _ uint32, maxLum uint32) {
	if w := wlCMInfos[info]; w != nil {
		w.targetMaxLum = maxLum
	}
}

// dispatchWaylandColor dispatches the color management queue's pending events.
func dispatchWaylandColor() {
	s := wlCMServer
	if s == nil {
		return
	}
	// No early return on 0 events: a query's roundtrip can dispatch an output change and leave wlCMDirty set.
	wlClient.dispatch(s.display, s.queue)
	if wlCMDirty {
		wlCMDirty = false
		displaysChangedCallback(0, 0, 0, 0)
	}
}

// queryWaylandMonitorHDR queries the active HDR state and luminance metadata of
// monitor via wp_color_management_v1 on Wayland. Returns zero on X11 or when
// the compositor does not advertise wp_color_manager_v1.
func queryWaylandMonitorHDR(monitor uintptr) displayHDRInfo {
	s := ensureWaylandColorServer()
	if s == nil || s.manager == 0 || monitor == 0 || gTypeIsA(monitor, wlColorMgmt.getMonitorType()) == 0 {
		return displayHDRInfo{}
	}
	wlOut := wlColorMgmt.getWLOutput(monitor)
	if wlOut == 0 {
		return displayHDRInfo{}
	}
	cmOut := s.outputs[wlOut]
	if cmOut == 0 {
		args := []uintptr{0, wlOut}
		cmOut = wlClient.marshal(s.manager, 1, wlColorMgmt.output, 1, 0, unsafe.SliceData(args))
		if cmOut == 0 {
			return displayHDRInfo{}
		}
		wlClient.setQueue(cmOut, s.queue)
		wlCMOutputs[cmOut] = s
		wlClient.addListener(cmOut, &wlColorMgmt.outputEvents[0], 0)
		s.outputs[wlOut] = cmOut
	}
	desc := wlClient.marshal(cmOut, 1, wlColorMgmt.imageDesc, 1, 0, unsafe.SliceData([]uintptr{0}))
	if desc == 0 {
		return displayHDRInfo{}
	}
	wlClient.setQueue(desc, s.queue)
	dw := &wlDescWait{}
	wlCMDescs[desc] = dw
	defer func() {
		delete(wlCMDescs, desc)
		wlClient.marshal(desc, 0, nil, 1, 1, nil)
	}()
	if wlClient.addListener(desc, &wlColorMgmt.descEvents[0], 0) != 0 ||
		wlClient.roundtrip(s.display, s.queue) < 0 || !dw.ready || dw.failed {
		return displayHDRInfo{}
	}
	infoObj := wlClient.marshal(desc, 1, wlColorMgmt.imageDescInfo, 1, 0, unsafe.SliceData([]uintptr{0}))
	if infoObj == 0 {
		return displayHDRInfo{}
	}
	wlClient.setQueue(infoObj, s.queue)
	iw := &wlInfoWait{}
	wlCMInfos[infoObj] = iw
	defer func() {
		delete(wlCMInfos, infoObj)
		wlClient.destroy(infoObj)
	}()
	if wlClient.addListener(infoObj, &wlColorMgmt.infoEvents[0], 0) != 0 ||
		wlClient.roundtrip(s.display, s.queue) < 0 || !iw.done {
		return displayHDRInfo{}
	}
	return interpretWaylandHDRInfo(iw.tfNamed, iw.refLum, iw.maxLum, iw.targetMaxLum)
}

func interpretWaylandHDRInfo(tfNamed, refLum, maxLum, targetMaxLum uint32) displayHDRInfo {
	var out displayHDRInfo
	if refLum > 0 {
		out.sdrWhiteLevel = float32(refLum)
	}
	peak := max(targetMaxLum, maxLum)
	if peak > 0 {
		out.maxLuminance = float32(peak)
	}
	isHDRTF := tfNamed == wpCMTFST2084PQ || tfNamed == wpCMTFHLG || tfNamed == wpCMTFExtLinear
	if isHDRTF || (out.maxLuminance > out.sdrWhiteLevel && out.sdrWhiteLevel > 0) {
		out.hdr = true
		out.supported = true
	}
	if out.hdr && out.maxLuminance > 0 && out.sdrWhiteLevel > 0 {
		out.headroom = max(out.maxLuminance/out.sdrWhiteLevel, 1.0)
	} else if !out.hdr {
		out.headroom = 1.0
	}
	return out
}
