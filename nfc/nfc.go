// Package nfc provides ISO-DEP NFC reader mode and Android Host-based Card
// Emulation (HCE) sessions.
//
// Experimental: this package's API may change while cross-platform NFC support
// settles.
package nfc

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

var (
	// ErrUnsupported says this platform or device does not support NFC.
	ErrUnsupported = errors.New("nfc: not supported on this platform")
	// ErrDisabled says NFC is turned off in system settings.
	ErrDisabled = errors.New("nfc: NFC is disabled")
	// ErrTagLost says the NFC link was lost or the tag was closed.
	ErrTagLost = errors.New("nfc: tag connection lost")
	// ErrClosed says the session or scope has closed.
	ErrClosed = errors.New("nfc: session closed")
)

// AdapterState reports whether the device's NFC hardware is usable.
type AdapterState uint8

const (
	StateUnsupported AdapterState = 0
	StateDisabled    AdapterState = 1
	StateReady       AdapterState = 2
)

func (s AdapterState) String() string {
	switch s {
	case StateDisabled:
		return "disabled"
	case StateReady:
		return "ready"
	default:
		return "unsupported"
	}
}

// StateInfo describes the device's NFC adapter state.
type StateInfo struct {
	State        AdapterState
	HCESupported bool
}

// DeactivateReason reports why an HCE link ended.
type DeactivateReason uint8

const (
	DeactivateLinkLoss   DeactivateReason = 0
	DeactivateDeselected DeactivateReason = 1
)

// Reader mode flags matching Android's NfcAdapter.FLAG_READER_*.
const (
	FlagNFC_A            uint32 = 1
	FlagNFC_B            uint32 = 2
	FlagSkipNDEFCheck    uint32 = 128
	FlagNoPlatformSounds uint32 = 256
)

// ReaderOptions configures an ISO-DEP reader session.
type ReaderOptions struct {
	// Flags selects NFC reader technologies. Zero uses
	// FlagNFC_A | FlagSkipNDEFCheck | FlagNoPlatformSounds.
	Flags uint32
	// OnTag is called on the engine goroutine when an ISO-DEP tag connects.
	OnTag func(tag *IsoDepTag)
	// OnError is called on the engine goroutine if reader mode fails to start.
	OnError func(err error)
}

// HostOptions configures an Android HCE session.
type HostOptions struct {
	// AIDs lists uppercase hex ISO 7816-4 Application Identifiers to serve
	// (matching android.nfc_hce_aids in nsgo.yaml).
	AIDs []string
	// OnAPDU is called on the engine goroutine for each incoming command APDU.
	// Call reply with the response APDU bytes (including trailing SW1 SW2).
	OnAPDU func(apdu []byte, reply func([]byte))
	// OnDeactivated is called on the engine goroutine when the reader drops
	// the link or selects another AID.
	OnDeactivated func(reason DeactivateReason)
	// OnError is called on the engine goroutine if HCE fails to start.
	OnError func(err error)
}

// ReaderSession controls an active NFC reader-mode session.
type ReaderSession struct {
	stop func()
}

// Close stops reader mode. It is safe to call multiple times.
func (s *ReaderSession) Close() {
	if s != nil && s.stop != nil {
		s.stop()
	}
}

// HostSession controls an active HCE session.
type HostSession struct {
	stop func()
}

// Close stops HCE preferred-service routing. It is safe to call multiple times.
func (s *HostSession) Close() {
	if s != nil && s.stop != nil {
		s.stop()
	}
}

// IsoDepTag is a connected ISO-DEP (ISO 14443-4) peer or contactless card.
type IsoDepTag struct {
	maxLen     int
	transceive func(ctx context.Context, apdu []byte) ([]byte, error)
	closeFn    func()
}

// MaxTransceiveLength reports the maximum APDU size accepted by the hardware.
func (t *IsoDepTag) MaxTransceiveLength() int {
	if t == nil {
		return 0
	}
	return t.maxLen
}

// Transceive sends one command APDU and waits for the response APDU.
// Safe to call from any goroutine.
func (t *IsoDepTag) Transceive(ctx context.Context, apdu []byte) ([]byte, error) {
	if t == nil || t.transceive == nil {
		return nil, ErrClosed
	}
	return t.transceive(ctx, apdu)
}

// Close disconnects the ISO-DEP link.
func (t *IsoDepTag) Close() {
	if t != nil && t.closeFn != nil {
		t.closeFn()
	}
}

// NewTestTag constructs an IsoDepTag backed by transceive for unit tests.
func NewTestTag(maxLen int, transceive func(ctx context.Context, apdu []byte) ([]byte, error)) *IsoDepTag {
	return &IsoDepTag{
		maxLen:     maxLen,
		transceive: transceive,
		closeFn:    func() {},
	}
}

// Supported reports whether this build target supports NFC sessions.
func Supported(cx *core.Scope) bool {
	return supported(cx)
}

// QueryState checks the device's current NFC adapter state and HCE support.
// done runs on the engine goroutine.
func QueryState(cx *core.Scope, done func(StateInfo)) {
	if done == nil {
		return
	}
	queryState(cx, done)
}

// OpenSettings opens the system NFC settings screen when available.
// done runs on the engine goroutine if non-nil.
func OpenSettings(cx *core.Scope, done func(opened bool)) {
	openSettings(cx, done)
}

// StartReader starts an ISO-DEP NFC reader session bound to cx.
func StartReader(cx *core.Scope, opts ReaderOptions) (*ReaderSession, error) {
	return startReader(cx, opts)
}

// StartHostEmulation starts an HCE session bound to cx.
func StartHostEmulation(cx *core.Scope, opts HostOptions) (*HostSession, error) {
	return startHostEmulation(cx, opts)
}

// SelectAIDAPDU builds an ISO 7816-4 SELECT by DF Name (AID) command APDU:
// 00 A4 04 00 <Lc> <AID> 00.
func SelectAIDAPDU(aidHex string) ([]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(aidHex))
	if err != nil {
		return nil, fmt.Errorf("nfc: invalid AID hex %q: %w", aidHex, err)
	}
	if len(raw) < 5 || len(raw) > 16 {
		return nil, fmt.Errorf("nfc: AID %q must be 5 to 16 bytes", aidHex)
	}
	apdu := make([]byte, 0, 6+len(raw))
	apdu = append(apdu, 0x00, 0xA4, 0x04, 0x00, byte(len(raw)))
	apdu = append(apdu, raw...)
	apdu = append(apdu, 0x00)
	return apdu, nil
}
