package nfc

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestSelectAIDAPDU(t *testing.T) {
	apdu, err := SelectAIDAPDU("F04352594348494301")
	if err != nil {
		t.Fatalf("SelectAIDAPDU: %v", err)
	}
	want, _ := hex.DecodeString("00A4040009F0435259434849430100")
	if !bytes.Equal(apdu, want) {
		t.Fatalf("SelectAIDAPDU = %X, want %X", apdu, want)
	}
	if _, err := SelectAIDAPDU("1234"); err == nil {
		t.Fatal("expected error for short AID")
	}
}

func TestAndroidWireCodecs(t *testing.T) {
	cmd := encodeAndroidStartHCECmd(42, []string{"F04352594348494301"})
	if cmd[0] != androidNFCCmdStartHCE {
		t.Fatalf("op = %d, want %d", cmd[0], androidNFCCmdStartHCE)
	}
	tr := encodeAndroidTransceiveCmd(7, 9, []byte{0x00, 0xA4})
	if tr[0] != androidNFCCmdTransceive || len(tr) != 15 {
		t.Fatalf("transceive len = %d, want 15", len(tr))
	}
}
