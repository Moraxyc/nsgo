package android

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNativeFocusRouteJava runs the runtime's NativeFocusRoute, which decides
// what a focusing native component hears as the window's focus moves.
func TestNativeFocusRouteJava(t *testing.T) {
	javac, java := androidJDK(t)
	src, classes := t.TempDir(), t.TempDir()
	harness := filepath.Join(src, "dev", "oneo", "nsgo", "NativeFocusRouteCheck.java")
	if err := os.MkdirAll(filepath.Dir(harness), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(harness, []byte(`package dev.oneo.nsgo;

public final class NativeFocusRouteCheck {
    public static void main(String[] args) {
        StringBuilder log = new StringBuilder();
        NativeFocusRoute<String> r = new NativeFocusRoute<>(new NativeFocusRoute.Host<String>() {
            public void focused(String n) { log.append("focus ").append(n).append('\n'); }
            public void blurred(String n, boolean report) { log.append(report ? "blur " : "gone ").append(n).append('\n'); }
            public void hand(String n, int direction) { log.append("hand ").append(n).append(' ').append(direction).append('\n'); }
            public void beside(String n, boolean backward) { log.append(backward ? "previous " : "next ").append(n).append('\n'); }
        });
        log.append("# Tab reaches a's view, which hands the focus into a field of its own\n");
        r.moved("a", true, NativeFocusRoute.FORWARD);
        r.handedIn("a", true);
        r.moved("a", false, 0);
        log.append("# Tab comes back to a's view from its own field\n");
        r.moved("a", true, NativeFocusRoute.FORWARD);
        log.append("# Ref.Focus gives a's view the focus again\n");
        r.moved("a", true, 0);
        log.append("# a's component keeps the focus on its view\n");
        r.handedIn("a", false);
        r.moved("a", true, 0);
        log.append("# the focus leaves for an engine view\n");
        r.moved(null, false, NativeFocusRoute.FORWARD);
        log.append("# a touch lands in b's own field\n");
        r.moved("b", false, 0);
        log.append("# Shift+Tab lands in a's own field\n");
        r.moved("a", false, NativeFocusRoute.BACKWARD);
        log.append("# a goes\n");
        r.gone("b");
        r.gone("a");
        r.moved(null, false, 0);
        System.out.print(log);
    }
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), javac, "-encoding", "UTF-8", "-d", classes, harness,
		filepath.Join("java", "dev", "oneo", "nsgo", "NativeFocusRoute.java")).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(t.Context(), java, "-cp", classes, "dev.oneo.nsgo.NativeFocusRouteCheck").CombinedOutput()
	if err != nil {
		t.Fatalf("java: %v\n%s", err, out)
	}
	want := `# Tab reaches a's view, which hands the focus into a field of its own
focus a
hand a 2
# Tab comes back to a's view from its own field
next a
# Ref.Focus gives a's view the focus again
hand a 0
# a's component keeps the focus on its view
# the focus leaves for an engine view
blur a
# a touch lands in b's own field
focus b
# Shift+Tab lands in a's own field
blur b
focus a
hand a 1
# a goes
gone a
`
	if got := string(out); got != want {
		t.Errorf("route:\n%s\nwant:\n%s", got, strings.TrimSpace(want))
	}
}

// TestNativeFocusPipeJava verifies Protocol.EXT_NATIVE_FOCUS framing,
// surface routing in Protocol.surfaceIdOfMessage, and Protocol.isExtended
// acceptance on the JVM.
func TestNativeFocusPipeJava(t *testing.T) {
	javac, java := androidJDK(t)
	src, classes := t.TempDir(), t.TempDir()
	harness := filepath.Join(src, "dev", "oneo", "nsgo", "NativeFocusPipeCheck.java")
	if err := os.MkdirAll(filepath.Dir(harness), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(harness, []byte(`package dev.oneo.nsgo;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;

public final class NativeFocusPipeCheck {
    public static void main(String[] args) throws Exception {
        if (!Protocol.isExtended(Protocol.EXT_NATIVE_FOCUS)) {
            throw new AssertionError("EXT_NATIVE_FOCUS rejected by Protocol.isExtended");
        }
        if ((Protocol.SUPPORTED_FEATURES & Protocol.FEAT_NATIVE_FOCUS) == 0) {
            throw new AssertionError("FEAT_NATIVE_FOCUS missing from SUPPORTED_FEATURES");
        }

        // Encode EXT_NATIVE_FOCUS reply, next and previous frames as Go writes them and read back via Protocol.readMessage.
        ByteArrayOutputStream wire = new ByteArrayOutputStream();
        DataOutputStream out = new DataOutputStream(wire);

        // 1. Reply on surface 7, node 42, request 9, moved=true
        writeExt(out, d -> {
            d.writeInt(7);
            d.writeInt(42);
            d.writeByte(Protocol.NATIVE_FOCUS_REPLY);
            d.writeInt(9);
            d.writeByte(1);
        });
        // 2. FocusNext on surface 0, node 11
        writeExt(out, d -> {
            d.writeInt(0);
            d.writeInt(11);
            d.writeByte(Protocol.NATIVE_FOCUS_NEXT);
        });
        // 3. FocusPrevious on client surface SURFACE_CLIENT_BASE + 3, node 12
        int clientSurface = Protocol.SURFACE_CLIENT_BASE + 3;
        writeExt(out, d -> {
            d.writeInt(clientSurface);
            d.writeInt(12);
            d.writeByte(Protocol.NATIVE_FOCUS_PREVIOUS);
        });

        DataInputStream in = new DataInputStream(new ByteArrayInputStream(wire.toByteArray()));

        Protocol.Message m1 = Protocol.readMessage(in);
        check(m1 != null && m1.kind == Protocol.EXTENDED, "m1 kind");
        check(Protocol.surfaceIdOfMessage(m1.kind, m1.payload) == 7, "m1 surface");
        DataInputStream d1 = new DataInputStream(new ByteArrayInputStream(m1.payload));
        check(d1.readUnsignedByte() == Protocol.EXT_NATIVE_FOCUS, "m1 ext");
        check(d1.readInt() == 7 && d1.readInt() == 42, "m1 target");
        check(d1.readUnsignedByte() == Protocol.NATIVE_FOCUS_REPLY, "m1 op");
        check(d1.readInt() == 9 && Protocol.flag(d1.readUnsignedByte(), 0), "m1 reply");

        Protocol.Message m2 = Protocol.readMessage(in);
        check(m2 != null && Protocol.surfaceIdOfMessage(m2.kind, m2.payload) == 0, "m2 surface");
        DataInputStream d2 = new DataInputStream(new ByteArrayInputStream(m2.payload));
        check(d2.readUnsignedByte() == Protocol.EXT_NATIVE_FOCUS, "m2 ext");
        check(d2.readInt() == 0 && d2.readInt() == 11 && d2.readUnsignedByte() == Protocol.NATIVE_FOCUS_NEXT, "m2 next");

        Protocol.Message m3 = Protocol.readMessage(in);
        check(m3 != null && Protocol.surfaceIdOfMessage(m3.kind, m3.payload) == clientSurface, "m3 surface");
        DataInputStream d3 = new DataInputStream(new ByteArrayInputStream(m3.payload));
        check(d3.readUnsignedByte() == Protocol.EXT_NATIVE_FOCUS, "m3 ext");
        check(d3.readInt() == clientSurface && d3.readInt() == 12 && d3.readUnsignedByte() == Protocol.NATIVE_FOCUS_PREVIOUS, "m3 prev");

        check(Protocol.readMessage(in) == null, "eof");
        System.out.println("ok");
    }

    private static void writeExt(DataOutputStream out, Protocol.Body body) throws Exception {
        ByteArrayOutputStream payload = new ByteArrayOutputStream();
        DataOutputStream d = new DataOutputStream(payload);
        d.writeByte(Protocol.EXT_NATIVE_FOCUS);
        body.write(d);
        byte[] bytes = payload.toByteArray();
        out.writeByte(Protocol.EXTENDED);
        out.writeInt(bytes.length);
        out.write(bytes);
    }

    private static void check(boolean ok, String label) {
        if (!ok) throw new AssertionError(label);
    }
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), javac, "-encoding", "UTF-8", "-d", classes, harness,
		filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java")).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(t.Context(), java, "-cp", classes, "dev.oneo.nsgo.NativeFocusPipeCheck").CombinedOutput()
	if err != nil {
		t.Fatalf("java: %v\n%s", err, out)
	}
	if strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("unexpected output: %q", string(out))
	}
}
