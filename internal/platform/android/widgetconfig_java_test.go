package android

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestWidgetConfigurationsJava runs the runtime's naming of configured widgets' timelines on a JVM against the values package widget's TestConfigurationDir pins, and its moving of configurations to restored widgets' new IDs.
func TestWidgetConfigurationsJava(t *testing.T) {
	javac, java := androidJDK(t)
	src, classes := t.TempDir(), t.TempDir()
	const harness = `package dev.oneo.nsgo;

import java.util.HashMap;
import java.util.Map;

public final class VerifyWidgetConfigurations {
    public static void main(String[] args) {
        HashMap<String, String> config = new HashMap<>();
        check(config, "");
        config.put("cluster", "");
        check(config, "");
        config.put("cluster", "prod");
        check(config, "c-b622f949886a8b93e69a601a66b365a3");
        config.put("cluster", "prod-東京");
        config.put("mode", "daily");
        config.put("unset", "");
        check(config, "c-a6a2bb02246deb525214ce0ad995bc69");

        // Widget 3 restores as 7 while widget 7 restores as 8: 7 keeps old 3's configuration.
        HashMap<String, Object> saved = new HashMap<>();
        saved.put("config.3", "three");
        saved.put("config.7", "seven");
        saved.put("config.9", "nine");
        saved.put("other", 1);
        HashMap<String, String> want = new HashMap<>();
        want.put("config.3", null);
        want.put("config.7", "three");
        want.put("config.8", "seven");
        restored(saved, new int[] {3, 7}, new int[] {7, 8}, want);
        // Swapped IDs.
        want.clear();
        want.put("config.3", "seven");
        want.put("config.7", "three");
        restored(saved, new int[] {3, 7}, new int[] {7, 3}, want);
        // Unconfigured old IDs and missing arrays change nothing.
        want.clear();
        want.put("config.12", "nine");
        want.put("config.9", null);
        restored(saved, new int[] {4, 9}, new int[] {11, 12}, want);
        want.clear();
        restored(saved, null, new int[] {1}, want);
        System.out.println("ok");
    }

    static void check(HashMap<String, String> config, String want) {
        String got = WidgetConfigurations.directory(config);
        if (!got.equals(want)) throw new AssertionError(config + ": " + got + ", want " + want);
    }

    static void restored(Map<String, ?> saved, int[] oldIds, int[] newIds, Map<String, String> want) {
        Map<String, String> got = WidgetConfigurations.restored(saved, oldIds, newIds);
        if (!got.equals(want)) throw new AssertionError(java.util.Arrays.toString(oldIds) + " -> " + java.util.Arrays.toString(newIds) + ": " + got + ", want " + want);
    }
}
`
	path := filepath.Join(src, "VerifyWidgetConfigurations.java")
	if err := os.WriteFile(path, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), javac, "-encoding", "UTF-8", "-d", classes, path, filepath.Join("java", "dev", "oneo", "nsgo", "WidgetConfigurations.java")).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(t.Context(), java, "-cp", classes, "dev.oneo.nsgo.VerifyWidgetConfigurations").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("java: %v\n%s", err, out)
	}
}

// TestWidgetFamiliesJava runs the runtime's choice of the family a placed
// widget draws on a JVM: from its width and height together, falling
// back to the nearest family its kind declares.
func TestWidgetFamiliesJava(t *testing.T) {
	const harness = `package dev.oneo.nsgo;

public final class VerifyWidgetFamilies {
    public static void main(String[] args) {
        String all = "small,medium,large,extra_large";
        check(all, 180, 180, "small");
        check(all, 180, 400, "small");
        check(all, 390, 180, "medium");
        check(all, 390, 290, "large");
        check(all, 700, 180, "medium");
        check(all, 700, 400, "extra_large");
        // A kind of small and medium draws its medium view on a widget
        // wide and tall, not its first.
        check("small,medium", 390, 290, "medium");
        check("small,medium", 180, 290, "small");
        check("small,medium", 700, 400, "medium");
        // A widget smaller than every family the kind declares draws the
        // smallest it does.
        check("medium,large", 180, 180, "medium");
        check("large", 390, 180, "large");
        // Accessory families have no home screen form.
        check("circular,medium", 180, 180, "medium");
        check("circular", 180, 180, "circular");
        check("", 180, 180, "small");
        checkImage("img-a", "img-b", false, "img-a");
        checkImage("img-a", "img-b", true, "img-b");
        checkImage("img-a", "", true, "img-a");
        checkImage("img-a", null, true, "img-a");
        checkImage("", "img-b", false, "");
        checkImage("", "img-b", true, "img-b");
        checkImage(null, null, false, "");
        System.out.println("ok");
    }

    static void check(String allowed, int width, int height, String want) {
        String got = WidgetFamilies.family(allowed, width, height);
        if (!got.equals(want)) throw new AssertionError(allowed + " at " + width + "x" + height + ": " + got + ", want " + want);
    }

    static void checkImage(String image, String darkImage, boolean dark, String want) {
        String got = WidgetFamilies.imageName(image, darkImage, dark);
        if (!got.equals(want)) throw new AssertionError(image + "/" + darkImage + " dark=" + dark + ": " + got + ", want " + want);
    }
}
`
	runJava(t, "VerifyWidgetFamilies", harness, "WidgetFamilies.java")
}
