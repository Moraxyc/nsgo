package nfc

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Android binary wire protocol shared between nfc_androidruntime.go and
// internal/platform/android/java/dev/oneo/nsgo/NfcBridge.java.
const (
	// Commands (Go -> Java over Protocol.EXT_NFC).
	androidNFCCmdQueryState   byte = 1
	androidNFCCmdOpenSettings byte = 2
	androidNFCCmdStartReader  byte = 3
	androidNFCCmdStopReader   byte = 4
	androidNFCCmdTransceive   byte = 5
	androidNFCCmdCloseTag     byte = 6
	androidNFCCmdStartHCE     byte = 7
	androidNFCCmdStopHCE      byte = 8
	androidNFCCmdHCEReply     byte = 9

	// Reports (Java -> Go over Protocol.NFC_REPORT).
	androidNFCRepState          byte = 1
	androidNFCRepSettingsOpened byte = 2
	androidNFCRepTagDiscovered  byte = 3
	androidNFCRepTransceive     byte = 4
	androidNFCRepHCECommand     byte = 5
	androidNFCRepHCEDeactivated byte = 6
	androidNFCRepReaderError    byte = 7
	androidNFCRepHCEError       byte = 8

	// Error codes in Android reports.
	androidNFCErrOK          byte = 0
	androidNFCErrUnsupported byte = 1
	androidNFCErrDisabled    byte = 2
	androidNFCErrTagLost     byte = 3
	androidNFCErrFailed      byte = 4
)

func encodeAndroidQueryStateCmd(reqID uint32) []byte {
	buf := make([]byte, 5)
	buf[0] = androidNFCCmdQueryState
	binary.BigEndian.PutUint32(buf[1:5], reqID)
	return buf
}

func encodeAndroidOpenSettingsCmd(reqID uint32) []byte {
	buf := make([]byte, 5)
	buf[0] = androidNFCCmdOpenSettings
	binary.BigEndian.PutUint32(buf[1:5], reqID)
	return buf
}

func encodeAndroidStartReaderCmd(sessionID, flags uint32) []byte {
	buf := make([]byte, 9)
	buf[0] = androidNFCCmdStartReader
	binary.BigEndian.PutUint32(buf[1:5], sessionID)
	binary.BigEndian.PutUint32(buf[5:9], flags)
	return buf
}

func encodeAndroidStopReaderCmd(sessionID uint32) []byte {
	buf := make([]byte, 5)
	buf[0] = androidNFCCmdStopReader
	binary.BigEndian.PutUint32(buf[1:5], sessionID)
	return buf
}

func encodeAndroidTransceiveCmd(tagID, reqID uint32, apdu []byte) []byte {
	buf := make([]byte, 0, 1+4+4+4+len(apdu))
	buf = append(buf, androidNFCCmdTransceive)
	buf = binary.BigEndian.AppendUint32(buf, tagID)
	buf = binary.BigEndian.AppendUint32(buf, reqID)
	buf = binary.BigEndian.AppendUint32(buf, uint32(len(apdu)))
	buf = append(buf, apdu...)
	return buf
}

func encodeAndroidCloseTagCmd(tagID uint32) []byte {
	buf := make([]byte, 5)
	buf[0] = androidNFCCmdCloseTag
	binary.BigEndian.PutUint32(buf[1:5], tagID)
	return buf
}

func encodeAndroidStartHCECmd(sessionID uint32, aids []string) []byte {
	size := 1 + 4 + 2
	for _, a := range aids {
		size += 2 + len(a)
	}
	buf := make([]byte, 0, size)
	buf = append(buf, androidNFCCmdStartHCE)
	buf = binary.BigEndian.AppendUint32(buf, sessionID)
	buf = binary.BigEndian.AppendUint16(buf, uint16(len(aids)))
	for _, a := range aids {
		buf = binary.BigEndian.AppendUint16(buf, uint16(len(a)))
		buf = append(buf, a...)
	}
	return buf
}

func encodeAndroidStopHCECmd(sessionID uint32) []byte {
	buf := make([]byte, 5)
	buf[0] = androidNFCCmdStopHCE
	binary.BigEndian.PutUint32(buf[1:5], sessionID)
	return buf
}

func encodeAndroidHCEReplyCmd(cmdID uint32, resp []byte) []byte {
	buf := make([]byte, 0, 1+4+4+len(resp))
	buf = append(buf, androidNFCCmdHCEReply)
	buf = binary.BigEndian.AppendUint32(buf, cmdID)
	buf = binary.BigEndian.AppendUint32(buf, uint32(len(resp)))
	buf = append(buf, resp...)
	return buf
}

func mapAndroidNFCError(code byte, msg string) error {
	switch code {
	case androidNFCErrOK:
		return nil
	case androidNFCErrUnsupported:
		if msg != "" {
			return fmt.Errorf("%w: %s", ErrUnsupported, msg)
		}
		return ErrUnsupported
	case androidNFCErrDisabled:
		if msg != "" {
			return fmt.Errorf("%w: %s", ErrDisabled, msg)
		}
		return ErrDisabled
	case androidNFCErrTagLost:
		if msg != "" {
			return fmt.Errorf("%w: %s", ErrTagLost, msg)
		}
		return ErrTagLost
	default:
		if msg == "" {
			msg = "NFC operation failed"
		}
		return errors.New("nfc: " + msg)
	}
}

type androidNFCReader struct {
	b []byte
}

func (r *androidNFCReader) u8() (byte, bool) {
	if len(r.b) < 1 {
		return 0, false
	}
	v := r.b[0]
	r.b = r.b[1:]
	return v, true
}

func (r *androidNFCReader) u32() (uint32, bool) {
	if len(r.b) < 4 {
		return 0, false
	}
	v := binary.BigEndian.Uint32(r.b[:4])
	r.b = r.b[4:]
	return v, true
}

func (r *androidNFCReader) bytes() ([]byte, bool) {
	n, ok := r.u32()
	if !ok || int(n) > len(r.b) {
		return nil, false
	}
	out := make([]byte, n)
	copy(out, r.b[:n])
	r.b = r.b[n:]
	return out, true
}

func (r *androidNFCReader) str() (string, bool) {
	b, ok := r.bytes()
	if !ok {
		return "", false
	}
	return string(b), true
}
