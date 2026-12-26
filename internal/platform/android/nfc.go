package android

import "encoding/binary"

// nfcUnavailableReply synthesizes an unsupported NFC report matching
// nfc/android_wire.go when an older Android runtime lacks extNFC or the pipe
// write fails, so package nfc callers never hang waiting for a reply.
func nfcUnavailableReply(cmd []byte) []byte {
	const (
		cmdQueryState   byte = 1
		cmdOpenSettings byte = 2
		cmdStartReader  byte = 3
		cmdTransceive   byte = 5
		cmdStartHCE     byte = 7

		repState          byte = 1
		repSettingsOpened byte = 2
		repTransceive     byte = 4
		repReaderError    byte = 7
		repHCEError       byte = 8

		errUnsupported byte = 1
	)
	if len(cmd) < 5 {
		return nil
	}
	const reason = "Android runtime does not support NFC"
	switch cmd[0] {
	case cmdQueryState:
		reqID := binary.BigEndian.Uint32(cmd[1:5])
		buf := make([]byte, 0, 1+4+1+1)
		buf = append(buf, repState)
		buf = binary.BigEndian.AppendUint32(buf, reqID)
		buf = append(buf, 0, 0) // StateUnsupported, hce=false
		return buf
	case cmdOpenSettings:
		reqID := binary.BigEndian.Uint32(cmd[1:5])
		buf := make([]byte, 0, 1+4+1)
		buf = append(buf, repSettingsOpened)
		buf = binary.BigEndian.AppendUint32(buf, reqID)
		buf = append(buf, 0)
		return buf
	case cmdStartReader:
		sessionID := binary.BigEndian.Uint32(cmd[1:5])
		buf := make([]byte, 0, 1+4+1+4+len(reason))
		buf = append(buf, repReaderError)
		buf = binary.BigEndian.AppendUint32(buf, sessionID)
		buf = append(buf, errUnsupported)
		buf = binary.BigEndian.AppendUint32(buf, uint32(len(reason)))
		buf = append(buf, reason...)
		return buf
	case cmdTransceive:
		if len(cmd) < 9 {
			return nil
		}
		tagID := binary.BigEndian.Uint32(cmd[1:5])
		reqID := binary.BigEndian.Uint32(cmd[5:9])
		buf := make([]byte, 0, 1+4+4+1+4+len(reason)+4)
		buf = append(buf, repTransceive)
		buf = binary.BigEndian.AppendUint32(buf, tagID)
		buf = binary.BigEndian.AppendUint32(buf, reqID)
		buf = append(buf, errUnsupported)
		buf = binary.BigEndian.AppendUint32(buf, uint32(len(reason)))
		buf = append(buf, reason...)
		buf = binary.BigEndian.AppendUint32(buf, 0)
		return buf
	case cmdStartHCE:
		sessionID := binary.BigEndian.Uint32(cmd[1:5])
		buf := make([]byte, 0, 1+4+1+4+len(reason))
		buf = append(buf, repHCEError)
		buf = binary.BigEndian.AppendUint32(buf, sessionID)
		buf = append(buf, errUnsupported)
		buf = binary.BigEndian.AppendUint32(buf, uint32(len(reason)))
		buf = append(buf, reason...)
		return buf
	default:
		return nil
	}
}
