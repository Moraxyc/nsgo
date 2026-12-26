package apk

import (
	"encoding/xml"
	"fmt"
	"strings"
)

const (
	// NFCHCEService is the runtime's Android HostApduService class name.
	NFCHCEService = "dev.oneo.nsgo.NfcHceService"

	nfcPermission  = "android.permission.NFC"
	nfcXMLName     = "nsgo_apduservice"
	nfcXMLFile     = "res/xml/" + nfcXMLName + ".xml"
	nfcMetaName    = "android.nfc.cardemulation.host_apdu_service"
	nfcActionHCE   = "android.nfc.cardemulation.action.HOST_APDU_SERVICE"
	nfcBindPerm    = "android.permission.BIND_NFC_SERVICE"
)

func (m Manifest) hasNFCHCE() bool {
	return len(m.NFCHCEAIDs) > 0
}

func (m Manifest) nfcXMLResourceID() uint32 {
	id := xmlResourceID(m)
	if m.networkPolicy() {
		id++
	}
	if m.Game {
		id++
	}
	id += uint32(len(m.Widgets))
	if len(m.Shortcuts) > 0 {
		id++
	}
	return id
}

func (m Manifest) nfcXMLResources() []xmlResource {
	if !m.hasNFCHCE() {
		return nil
	}
	return []xmlResource{{
		name: nfcXMLName,
		file: nfcXMLFile,
		node: func() *node { return nfcHCEConfig(m) },
	}}
}

func nfcHCEConfig(m Manifest) *node {
	descRef := fmt.Sprintf("@0x%08x", nameResourceID(m.Icon != nil))
	root := &node{name: xml.Name{Local: "host-apdu-service"}}
	setAttr(root, androidNS, "description", descRef)
	setAttr(root, androidNS, "requireDeviceUnlock", "false")

	group := &node{name: xml.Name{Local: "aid-group"}}
	setAttr(group, androidNS, "description", descRef)
	setAttr(group, androidNS, "category", "other")
	for _, aid := range m.NFCHCEAIDs {
		filter := &node{name: xml.Name{Local: "aid-filter"}}
		setAttr(filter, androidNS, "name", strings.ToUpper(strings.TrimSpace(aid)))
		group.kids = append(group.kids, filter)
	}
	root.kids = append(root.kids, group)
	return root
}

func validNFCAID(aid string) error {
	s := strings.ToUpper(strings.TrimSpace(aid))
	if len(s) < 10 || len(s) > 32 || len(s)%2 != 0 {
		return fmt.Errorf("manifest: NFC HCE AID %q must be 5 to 16 bytes (10 to 32 hex chars)", aid)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'F')) {
			return fmt.Errorf("manifest: NFC HCE AID %q contains non-hex character %q", aid, c)
		}
	}
	return nil
}

func nfcHCEServiceNode(xmlResID uint32) *node {
	svc := &node{name: xml.Name{Local: "service"}}
	setAttr(svc, androidNS, "name", NFCHCEService)
	setAttr(svc, androidNS, "exported", "true")
	setAttr(svc, androidNS, "permission", nfcBindPerm)

	filter := &node{name: xml.Name{Local: "intent-filter"}}
	action := &node{name: xml.Name{Local: "action"}}
	setAttr(action, androidNS, "name", nfcActionHCE)
	filter.kids = append(filter.kids, action)
	svc.kids = append(svc.kids, filter)

	meta := &node{name: xml.Name{Local: "meta-data"}}
	setAttr(meta, androidNS, "name", nfcMetaName)
	setAttr(meta, androidNS, "resource", fmt.Sprintf("@0x%08x", xmlResID))
	svc.kids = append(svc.kids, meta)
	return svc
}
