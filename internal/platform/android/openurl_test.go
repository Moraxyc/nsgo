package android

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestOpenURLJava opens URLs with Services.openURL against stand-ins for Android's classes: a web address that the app itself handles, one of its app_links, goes to the browser, and every other URL to the app that handles it.
func TestOpenURLJava(t *testing.T) {
	javac, java := androidJDK(t)
	source, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Services.java"))
	if err != nil {
		t.Fatal(err)
	}
	dir, classes := t.TempDir(), t.TempDir()
	check := filepath.Join(dir, "OpenURLCheck.java")
	harness := strings.Replace(openURLCheck, "OPEN_URL", javaMethod(t, string(source), "static boolean openURL(Context context, String url)"), 1)
	if err := os.WriteFile(check, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), javac, "-encoding", "UTF-8", "-d", classes, check).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), java, "-cp", classes, "OpenURLCheck").CombinedOutput(); err != nil {
		t.Fatalf("java: %v\n%s", err, out)
	}
}

const openURLCheck = `
final class OpenURLCheck {
    static class ActivityNotFoundException extends RuntimeException {}
    static class PackageManager {}

    record ComponentName(String getPackageName) {}

    record Uri(String value) {
        static Uri parse(String s) { return new Uri(s); }
        static Uri fromParts(String scheme, String part, String fragment) { return new Uri(scheme + ":" + part); }
        String getScheme() { return value.substring(0, value.indexOf(':')); }
    }

    static class Intent {
        static final String ACTION_VIEW = "view", CATEGORY_BROWSABLE = "browsable";
        static final int FLAG_ACTIVITY_NEW_TASK = 1;
        final String action;
        final Uri data;
        String category;
        Intent selector;
        int flags;

        Intent(String action, Uri data) {
            this.action = action;
            this.data = data;
        }

        Intent addCategory(String category) {
            this.category = category;
            return this;
        }

        Uri getData() { return data; }
        void setSelector(Intent selector) { this.selector = selector; }
        void addFlags(int flags) { this.flags |= flags; }

        ComponentName resolveActivity(PackageManager pm) {
            if (data.value().startsWith("https://app.example/") || data.value().startsWith("example:")) return new ComponentName("dev.example.app");
            return data.value().startsWith("https://") ? new ComponentName("org.browser") : null;
        }
    }

    static class Context {
        Intent started;
        boolean none;
        PackageManager getPackageManager() { return new PackageManager(); }
        String getPackageName() { return "dev.example.app"; }
        void startActivity(Intent intent) {
            if (none) throw new ActivityNotFoundException();
            started = intent;
        }
    }

    static class Activity extends Context {}

    OPEN_URL

    static void check(String url, boolean browser) {
        Activity activity = new Activity();
        if (!openURL(activity, url)) throw new AssertionError(url + " did not open");
        Intent intent = activity.started;
        if (!intent.action.equals("view") || !intent.data.value().equals(url)) throw new AssertionError(url + " reached the other app as " + intent.action + " " + intent.data);
        Intent selector = intent.selector;
        boolean chosen = selector != null && selector.action.equals("view") && "browsable".equals(selector.category) && selector.data.value().equals("https:");
        if (chosen != browser) throw new AssertionError(url + ": browser chosen " + chosen + ", want " + browser);
    }

    public static void main(String[] args) {
        check("https://app.example/orders/1", true);
        check("https://elsewhere.example/", false);
        check("example://orders/1", false);
        check("mailto:someone@example.com", false);
        Activity activity = new Activity();
        activity.none = true;
        if (openURL(activity, "https://app.example/orders/1")) throw new AssertionError("opened without a browser");
    }
}
`
