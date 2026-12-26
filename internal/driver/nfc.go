package driver

import "sync"

var boundNFC sync.Map // map[any]any

// BindNFC binds a per-root synthetic NFC host for nsgotest to key
// (a root *core.Scope) and returns a function that removes the binding.
func BindNFC[B any](key any, host B) func() {
	if key == nil {
		return func() {}
	}
	boundNFC.Store(key, host)
	return func() { boundNFC.Delete(key) }
}

// NFCFor returns the NFC host bound to key, or the zero value of B when none
// is bound.
func NFCFor[B any](key any) B {
	var zero B
	if key == nil {
		return zero
	}
	v, ok := boundNFC.Load(key)
	if !ok {
		return zero
	}
	b, _ := v.(B)
	return b
}

// nfcStream bridges package nfc to the Android Java runtime's NfcAdapter /
// HostApduService outside any single view.
var nfcStream serviceBridge

// SendNFC sends package nfc's binary command to the Android runtime once it
// has connected.
func SendNFC(msg []byte) {
	nfcStream.commands.push(msg)
}

// ConnectNFC connects the Android backend's command sender for package nfc,
// draining any commands that waited. Passing nil disconnects it.
func ConnectNFC(send func([]byte)) {
	nfcStream.commands.set(send)
}

// NFCConnected reports whether an Android NFC bridge is connected.
func NFCConnected() bool {
	return nfcStream.commands.connected()
}

// HearNFC registers package nfc's handler for binary reports coming from the
// Android runtime. The handler must not block the pipe reader goroutine.
func HearNFC(fn func([]byte)) {
	nfcStream.reports.set(fn)
}

// ReportNFC hands package nfc a binary report from the Android runtime.
func ReportNFC(report []byte) {
	nfcStream.reports.push(report)
}
