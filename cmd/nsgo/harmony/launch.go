package harmony

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// LaunchScreen holds the HarmonyOS start window's background color and icon,
// with optional dark-appearance overrides.
type LaunchScreen struct {
	Light LaunchAppearance
	Dark  LaunchAppearance
}

// LaunchAppearance holds an opaque #RRGGBB background color and a PNG image
// for the HarmonyOS start window. Empty values leave the host's default or
// the light entry in effect.
type LaunchAppearance struct {
	Background string
	Image      []byte
}

const (
	launchBackgroundName = "start_window_background"
	launchIconName       = "nsgo_launch_image"
	launchBaseImageFile  = "resources/base/media/" + launchIconName + ".png"
	launchDarkImageFile  = "resources/dark/media/" + launchIconName + ".png"
)

func (s *LaunchScreen) isEmpty() bool {
	return s == nil || (s.Light.Background == "" && len(s.Light.Image) == 0 && s.Dark.Background == "" && len(s.Dark.Image) == 0)
}

func (s *LaunchScreen) validate() error {
	if s.isEmpty() {
		return nil
	}
	if s.Light.Background != "" && !validHexColor(s.Light.Background) {
		return fmt.Errorf("harmonyos: launch_screen.background %q is not a #RRGGBB color", s.Light.Background)
	}
	if s.Dark.Background != "" && !validHexColor(s.Dark.Background) {
		return fmt.Errorf("harmonyos: launch_screen.dark.background %q is not a #RRGGBB color", s.Dark.Background)
	}
	if len(s.Dark.Image) > 0 && len(s.Light.Image) == 0 {
		return errors.New("harmonyos: launch_screen.dark.image requires launch_screen.image")
	}
	return nil
}

func validHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func launchColorJSON(color string) ([]byte, error) {
	type colorEntry struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	return marshalJSONNoEscape(struct {
		Color []colorEntry `json:"color"`
	}{
		Color: []colorEntry{{Name: launchBackgroundName, Value: strings.ToLower(color)}},
	})
}

// RestoolV2 resources.index binary format constants, matching OpenHarmony's
// global_resource_management (res_common.h, res_desc.h, hap_parser_v2.cpp).
const (
	resVersionLen    = 128
	resHeaderLen     = 140
	resKeyHeaderLen  = 12
	resKeyParamLen   = 8
	resIDsHeaderLen  = 16
	resTypeInfoLen   = 12
	resItemLen       = 12
	resDataHeaderLen = 12
	resInfoLen       = 12
	resConfigItemLen = 8
	resMaxKeyParams  = 32

	keyTypeColorMode = 6
	colorModeDark    = 0

	resTypeColor = 14
	resTypeMedia = 19
)

type resKeyParam struct {
	kind  uint32
	value uint32
}

type resKey struct {
	id     uint32
	params []resKeyParam
}

type resIndexValue struct {
	cfgID uint32
	raw   []byte // uint16 LE length prefix followed by payload bytes
}

type resIndexItem struct {
	id     uint32
	name   string
	values []resIndexValue
}

type resTypeGroup struct {
	resType uint32
	items   []resIndexItem
}

type resIndex struct {
	version [resVersionLen]byte
	keys    []resKey
	types   []resTypeGroup
}

func encodeResString(s string) []byte {
	out := make([]byte, 2+len(s))
	binary.LittleEndian.PutUint16(out[:2], uint16(len(s)))
	copy(out[2:], s)
	return out
}

func decodeResString(raw []byte) (string, error) {
	if len(raw) < 2 {
		return "", errors.New("harmonyos: short resources.index string")
	}
	n := int(binary.LittleEndian.Uint16(raw[:2]))
	if 2+n != len(raw) {
		return "", errors.New("harmonyos: malformed resources.index string length")
	}
	return string(raw[2:]), nil
}

// parseResIndex parses an OpenHarmony RestoolV2 resources.index file.
func parseResIndex(data []byte) (*resIndex, error) {
	if len(data) < resHeaderLen {
		return nil, errors.New("harmonyos: resources.index is shorter than its header")
	}
	if !bytes.HasPrefix(data[:resVersionLen], []byte("RestoolV2")) {
		return nil, errors.New("harmonyos: resources.index is not RestoolV2")
	}
	fileLen := binary.LittleEndian.Uint32(data[128:132])
	keyCount := binary.LittleEndian.Uint32(data[132:136])
	dataOffset := binary.LittleEndian.Uint32(data[136:140])
	if int(fileLen) != len(data) {
		return nil, fmt.Errorf("harmonyos: resources.index size %d does not match header %d", len(data), fileLen)
	}
	if keyCount == 0 || uint64(dataOffset) > uint64(len(data)) {
		return nil, errors.New("harmonyos: invalid resources.index header")
	}

	idx := &resIndex{}
	copy(idx.version[:], data[:resVersionLen])

	off := uint64(resHeaderLen)
	dataOff := uint64(dataOffset)
	idx.keys = make([]resKey, 0, keyCount)
	for range keyCount {
		if off+resKeyHeaderLen > dataOff {
			return nil, errors.New("harmonyos: truncated KEYS header in resources.index")
		}
		if string(data[off:off+4]) != "KEYS" {
			return nil, errors.New("harmonyos: missing KEYS tag in resources.index")
		}
		cfgID := binary.LittleEndian.Uint32(data[off+4 : off+8])
		paramCount := binary.LittleEndian.Uint32(data[off+8 : off+12])
		if paramCount > resMaxKeyParams {
			return nil, errors.New("harmonyos: KEYS param count out of range in resources.index")
		}
		off += resKeyHeaderLen
		if off+uint64(paramCount)*resKeyParamLen > dataOff {
			return nil, errors.New("harmonyos: truncated KEYS params in resources.index")
		}
		params := make([]resKeyParam, paramCount)
		for i := range params {
			params[i] = resKeyParam{
				kind:  binary.LittleEndian.Uint32(data[off : off+4]),
				value: binary.LittleEndian.Uint32(data[off+4 : off+8]),
			}
			off += resKeyParamLen
		}
		idx.keys = append(idx.keys, resKey{id: cfgID, params: params})
	}

	if off+resIDsHeaderLen > dataOff {
		return nil, errors.New("harmonyos: truncated IDSS header in resources.index")
	}
	if string(data[off:off+4]) != "IDSS" {
		return nil, errors.New("harmonyos: missing IDSS tag in resources.index")
	}
	idsLen := binary.LittleEndian.Uint32(data[off+4 : off+8])
	typeCount := binary.LittleEndian.Uint32(data[off+8 : off+12])
	idCount := binary.LittleEndian.Uint32(data[off+12 : off+16])
	if off+uint64(idsLen) != dataOff || typeCount == 0 || idCount == 0 {
		return nil, errors.New("harmonyos: invalid IDSS block in resources.index")
	}
	off += resIDsHeaderLen

	if dataOff+resDataHeaderLen > uint64(len(data)) || string(data[dataOff:dataOff+4]) != "DATA" {
		return nil, errors.New("harmonyos: missing DATA block in resources.index")
	}

	idx.types = make([]resTypeGroup, 0, typeCount)
	var seenIDs uint32
	for range typeCount {
		if off+resTypeInfoLen > dataOff {
			return nil, errors.New("harmonyos: truncated TypeInfo in resources.index")
		}
		typeStart := off
		resType := binary.LittleEndian.Uint32(data[off : off+4])
		typeLen := binary.LittleEndian.Uint32(data[off+4 : off+8])
		count := binary.LittleEndian.Uint32(data[off+8 : off+12])
		typeEnd := typeStart + uint64(typeLen)
		if typeEnd > dataOff {
			return nil, errors.New("harmonyos: TypeInfo exceeds IDSS block in resources.index")
		}
		off += resTypeInfoLen

		items := make([]resIndexItem, 0, count)
		for range count {
			if off+resItemLen > typeEnd {
				return nil, errors.New("harmonyos: truncated ResItem in resources.index")
			}
			resID := binary.LittleEndian.Uint32(data[off : off+4])
			itemOff := uint64(binary.LittleEndian.Uint32(data[off+4 : off+8]))
			nameLen := uint64(binary.LittleEndian.Uint32(data[off+8 : off+12]))
			off += resItemLen
			if off+nameLen > typeEnd {
				return nil, errors.New("harmonyos: truncated ResItem name in resources.index")
			}
			name := string(data[off : off+nameLen])
			off += nameLen

			vals, err := parseResItemValues(data, dataOff, itemOff, resID)
			if err != nil {
				return nil, err
			}
			items = append(items, resIndexItem{id: resID, name: name, values: vals})
			seenIDs++
		}
		if off != typeEnd {
			return nil, errors.New("harmonyos: trailing bytes in TypeInfo of resources.index")
		}
		idx.types = append(idx.types, resTypeGroup{resType: resType, items: items})
	}
	if off != dataOff || seenIDs != idCount {
		return nil, errors.New("harmonyos: IDSS count or offset mismatch in resources.index")
	}
	return idx, nil
}

func parseResItemValues(data []byte, dataOff, itemOff uint64, wantID uint32) ([]resIndexValue, error) {
	total := uint64(len(data))
	if itemOff < dataOff+resDataHeaderLen || itemOff+resInfoLen > total {
		return nil, errors.New("harmonyos: ResInfo offset out of bounds in resources.index")
	}
	resID := binary.LittleEndian.Uint32(data[itemOff : itemOff+4])
	valCount := binary.LittleEndian.Uint32(data[itemOff+8 : itemOff+12])
	if resID != wantID {
		return nil, fmt.Errorf("harmonyos: ResInfo id %#x does not match %#x", resID, wantID)
	}
	pos := itemOff + resInfoLen
	if pos+uint64(valCount)*resConfigItemLen > total {
		return nil, errors.New("harmonyos: ConfigItem list out of bounds in resources.index")
	}
	vals := make([]resIndexValue, 0, valCount)
	for range valCount {
		cfgID := binary.LittleEndian.Uint32(data[pos : pos+4])
		valOff := uint64(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += resConfigItemLen
		if valOff+2 > total {
			return nil, errors.New("harmonyos: value offset out of bounds in resources.index")
		}
		valLen := uint64(binary.LittleEndian.Uint16(data[valOff : valOff+2]))
		if valOff+2+valLen > total {
			return nil, errors.New("harmonyos: value payload out of bounds in resources.index")
		}
		raw := make([]byte, 2+valLen)
		copy(raw, data[valOff:valOff+2+valLen])
		vals = append(vals, resIndexValue{cfgID: cfgID, raw: raw})
	}
	return vals, nil
}

// applyLaunchScreen updates start_window_background and nsgo_launch_image in
// idx for light (base) and dark appearances, returning their resource IDs.
func (idx *resIndex) applyLaunchScreen(s LaunchScreen, moduleName string) (bgID, iconID uint32) {
	if moduleName == "" {
		moduleName = "entry"
	}
	baseCfgID := idx.ensureKey(nil)
	darkParam := []resKeyParam{{kind: keyTypeColorMode, value: colorModeDark}}
	darkCfgID, hasDarkCfg := idx.findKey(darkParam)
	if !hasDarkCfg && (s.Dark.Background != "" || len(s.Dark.Image) > 0) {
		darkCfgID = idx.ensureKey(darkParam)
		hasDarkCfg = true
	}

	bgItem := idx.ensureItem(resTypeColor, launchBackgroundName)
	if s.Light.Background != "" {
		bgItem.setValue(baseCfgID, encodeResString(strings.ToLower(s.Light.Background)))
	}
	if s.Dark.Background != "" {
		bgItem.setValue(darkCfgID, encodeResString(strings.ToLower(s.Dark.Background)))
	} else if hasDarkCfg {
		bgItem.deleteValue(darkCfgID)
	}
	bgID = bgItem.id

	if len(s.Light.Image) > 0 {
		iconItem := idx.ensureItem(resTypeMedia, launchIconName)
		iconItem.setValue(baseCfgID, encodeResString(moduleName+"/"+launchBaseImageFile))
		if len(s.Dark.Image) > 0 {
			iconItem.setValue(darkCfgID, encodeResString(moduleName+"/"+launchDarkImageFile))
		} else if hasDarkCfg {
			iconItem.deleteValue(darkCfgID)
		}
		iconID = iconItem.id
	}

	if hasDarkCfg && !idx.configReferenced(darkCfgID) {
		idx.keys = slices.DeleteFunc(idx.keys, func(k resKey) bool { return k.id == darkCfgID })
	}
	return bgID, iconID
}

func (idx *resIndex) findKey(params []resKeyParam) (uint32, bool) {
	for _, k := range idx.keys {
		if slices.Equal(k.params, params) {
			return k.id, true
		}
	}
	return 0, false
}

func (idx *resIndex) ensureKey(params []resKeyParam) uint32 {
	if id, ok := idx.findKey(params); ok {
		return id
	}
	var next uint32
	for _, k := range idx.keys {
		if k.id >= next {
			next = k.id + 1
		}
	}
	idx.keys = append(idx.keys, resKey{id: next, params: slices.Clone(params)})
	return next
}

func (idx *resIndex) configReferenced(cfgID uint32) bool {
	for _, g := range idx.types {
		for _, item := range g.items {
			for _, v := range item.values {
				if v.cfgID == cfgID {
					return true
				}
			}
		}
	}
	return false
}

func (idx *resIndex) nextID() uint32 {
	const baseID uint32 = 0x01000000
	next := baseID
	for _, g := range idx.types {
		for _, item := range g.items {
			if item.id >= next {
				next = item.id + 1
			}
		}
	}
	return next
}

func (idx *resIndex) ensureItem(resType uint32, name string) *resIndexItem {
	for gi := range idx.types {
		if idx.types[gi].resType != resType {
			continue
		}
		for ii := range idx.types[gi].items {
			if idx.types[gi].items[ii].name == name {
				return &idx.types[gi].items[ii]
			}
		}
		id := idx.nextID()
		idx.types[gi].items = append(idx.types[gi].items, resIndexItem{id: id, name: name})
		return &idx.types[gi].items[len(idx.types[gi].items)-1]
	}
	id := idx.nextID()
	idx.types = append(idx.types, resTypeGroup{
		resType: resType,
		items:   []resIndexItem{{id: id, name: name}},
	})
	return &idx.types[len(idx.types)-1].items[0]
}

func (item *resIndexItem) setValue(cfgID uint32, raw []byte) {
	for i := range item.values {
		if item.values[i].cfgID == cfgID {
			item.values[i].raw = raw
			return
		}
	}
	item.values = append(item.values, resIndexValue{cfgID: cfgID, raw: raw})
}

func (item *resIndexItem) deleteValue(cfgID uint32) {
	item.values = slices.DeleteFunc(item.values, func(v resIndexValue) bool {
		return v.cfgID == cfgID
	})
}

// marshal encodes idx back into OpenHarmony's RestoolV2 resources.index format.
func (idx *resIndex) marshal() ([]byte, error) {
	if len(idx.keys) == 0 {
		return nil, errors.New("harmonyos: resources.index has no KEYS")
	}

	keysLen := uint32(0)
	for _, k := range idx.keys {
		keysLen += resKeyHeaderLen + uint32(len(k.params))*resKeyParamLen
	}

	idsLen := uint32(resIDsHeaderLen)
	totalIDs := uint32(0)
	dataTableLen := uint32(resDataHeaderLen)
	for _, g := range idx.types {
		typeLen := uint32(resTypeInfoLen)
		for _, item := range g.items {
			typeLen += resItemLen + uint32(len(item.name))
			dataTableLen += resInfoLen + uint32(len(item.values))*resConfigItemLen
			totalIDs++
		}
		idsLen += typeLen
	}

	dataOffset := uint32(resHeaderLen) + keysLen + idsLen
	poolStart := dataOffset + dataTableLen

	// Lay out the value pool in ascending (id, cfgID) order so untouched
	// entries match restool's output byte for byte.
	type poolRef struct {
		gi, ii, vi int
		id, cfgID  uint32
	}
	var refs []poolRef
	for gi, g := range idx.types {
		for ii, item := range g.items {
			for vi, v := range item.values {
				refs = append(refs, poolRef{gi: gi, ii: ii, vi: vi, id: item.id, cfgID: v.cfgID})
			}
		}
	}
	slices.SortStableFunc(refs, func(a, b poolRef) int {
		if a.id != b.id {
			if a.id < b.id {
				return -1
			}
			return 1
		}
		if a.cfgID < b.cfgID {
			return -1
		}
		if a.cfgID > b.cfgID {
			return 1
		}
		return 0
	})

	valOffsets := make([][][]uint32, len(idx.types))
	for gi, g := range idx.types {
		valOffsets[gi] = make([][]uint32, len(g.items))
		for ii, item := range g.items {
			valOffsets[gi][ii] = make([]uint32, len(item.values))
		}
	}
	var pool bytes.Buffer
	for _, r := range refs {
		valOffsets[r.gi][r.ii][r.vi] = poolStart + uint32(pool.Len())
		pool.Write(idx.types[r.gi].items[r.ii].values[r.vi].raw)
	}

	totalLen := poolStart + uint32(pool.Len())
	buf := bytes.NewBuffer(make([]byte, 0, totalLen))
	put32 := func(v uint32) {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], v)
		buf.Write(b[:])
	}

	// ResIndexHeader (140 bytes)
	buf.Write(idx.version[:])
	put32(totalLen)
	put32(uint32(len(idx.keys)))
	put32(dataOffset)

	// KEYS blocks
	for _, k := range idx.keys {
		buf.WriteString("KEYS")
		put32(k.id)
		put32(uint32(len(k.params)))
		for _, p := range k.params {
			put32(p.kind)
			put32(p.value)
		}
	}

	// Precompute each ResInfo offset in DATA.
	itemOffsets := make([][]uint32, len(idx.types))
	curData := dataOffset + resDataHeaderLen
	for gi, g := range idx.types {
		itemOffsets[gi] = make([]uint32, len(g.items))
		for ii, item := range g.items {
			itemOffsets[gi][ii] = curData
			curData += resInfoLen + uint32(len(item.values))*resConfigItemLen
		}
	}

	// IDSS block
	buf.WriteString("IDSS")
	put32(idsLen)
	put32(uint32(len(idx.types)))
	put32(totalIDs)
	for gi, g := range idx.types {
		typeLen := uint32(resTypeInfoLen)
		for _, item := range g.items {
			typeLen += resItemLen + uint32(len(item.name))
		}
		put32(g.resType)
		put32(typeLen)
		put32(uint32(len(g.items)))
		for ii, item := range g.items {
			put32(item.id)
			put32(itemOffsets[gi][ii])
			put32(uint32(len(item.name)))
			buf.WriteString(item.name)
		}
	}

	// DATA block
	buf.WriteString("DATA")
	put32(dataTableLen)
	put32(totalIDs)
	for gi, g := range idx.types {
		for ii, item := range g.items {
			put32(item.id)
			put32(resInfoLen + uint32(len(item.values))*resConfigItemLen)
			put32(uint32(len(item.values)))
			for vi, v := range item.values {
				put32(v.cfgID)
				put32(valOffsets[gi][ii][vi])
			}
		}
	}

	// Value pool
	buf.Write(pool.Bytes())
	return buf.Bytes(), nil
}
