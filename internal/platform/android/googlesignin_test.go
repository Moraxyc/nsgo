package android

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestGoogleSignInCapabilityAndProtocol(t *testing.T) {
	if capGoogleSignIn == 0 || capGoogleSignIn&(capGoogleSignIn-1) != 0 {
		t.Fatalf("capGoogleSignIn %d is not a single bit", capGoogleSignIn)
	}
	if capGoogleSignIn&(capClipboardWriteResult|capAccessibilityCurrent|capTreeOrder|capCanvasTextLanguage) != 0 {
		t.Fatalf("capGoogleSignIn %d collides with existing eighth capability bits", capGoogleSignIn)
	}
	for _, tc := range []struct {
		third, eighth byte
		want          bool
	}{
		{0, 0, false},
		{0, capGoogleSignIn, false},
		{capExtendedMessages, 0, false},
		{capExtendedMessages, capGoogleSignIn, true},
		{capExtendedMessages, capClipboardWriteResult | capGoogleSignIn, true},
	} {
		if got := googleSignInSupported(tc.third, tc.eighth); got != tc.want {
			t.Errorf("third=%d eighth=%d: googleSignInSupported = %v, want %v", tc.third, tc.eighth, got, tc.want)
		}
	}

	testhost.RequireSource(t)
	protocol, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{
		"CAP_GOOGLE_SIGN_IN":   capGoogleSignIn,
		"EXT_GOOGLE_SIGN_IN":   39,
		"GOOGLE_SIGN_IN_REPLY": 64,
	} {
		m := regexp.MustCompile(`static final int ` + name + ` = (\d+);`).FindSubmatch(protocol)
		if m == nil || string(m[1]) != strconv.Itoa(want) {
			t.Errorf("Protocol.java %s = %q, want %d", name, m, want)
		}
	}

	view, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "NsgoView.java"))
	if err != nil {
		t.Fatal(err)
	}
	viewSrc := string(view)
	for _, want := range []string{
		"Protocol.CAP_GOOGLE_SIGN_IN",
		"case Protocol.EXT_GOOGLE_SIGN_IN:",
		"GoogleSignIn.handle(",
		"GoogleSignIn.isSdkPresent()",
		"public void setGoogleSignInBridge(NsgoGoogleSignInBridge bridge)",
		"public void onGoogleSignInBridgeChanged()",
	} {
		if !strings.Contains(viewSrc, want) {
			t.Errorf("NsgoView.java missing expected GoogleSignIn wiring %q", want)
		}
	}

	engine, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "NsgoEngine.java"))
	if err != nil {
		t.Fatal(err)
	}
	engineSrc := string(engine)
	for _, want := range []string{
		"public void setGoogleSignInBridge(NsgoGoogleSignInBridge bridge)",
		"public NsgoGoogleSignInBridge getGoogleSignInBridge()",
		"boolean hasGoogleSignInBridge()",
		"onGoogleSignInBridgeChanged()",
	} {
		if !strings.Contains(engineSrc, want) {
			t.Errorf("NsgoEngine.java missing expected GoogleSignIn wiring %q", want)
		}
	}

	// Ensure NSGo's Java runtime stays 100% free of AndroidX Credentials / Google Identity / GMS imports.
	for _, name := range []string{"NsgoGoogleSignInBridge.java", "GoogleSignIn.java", "NsgoEngine.java", "NsgoView.java", "Protocol.java"} {
		src, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(src)
		for _, forbidden := range []string{
			"import androidx.credentials",
			"import com.google.android.libraries.identity.googleid",
			"import com.google.android.gms",
		} {
			if strings.Contains(text, forbidden) {
				t.Errorf("%s must not contain %q", name, forbidden)
			}
		}
	}

	// Verify runtime/play-review.pro keeps every reflected Credential Manager / Google ID class.
	proBytes, err := os.ReadFile(filepath.Join("runtime", "play-review.pro"))
	if err != nil {
		t.Fatal(err)
	}
	pro := string(proBytes)
	for _, keep := range []string{
		"-keep interface androidx.credentials.CredentialManager",
		"-keep class androidx.credentials.GetCredentialRequest$Builder",
		"-keep class androidx.credentials.CredentialOption",
		"-keep interface androidx.credentials.CredentialManagerCallback",
		"-keep class androidx.credentials.exceptions.GetCredentialCancellationException",
		"-keep class androidx.credentials.exceptions.NoCredentialException",
		"-keep class androidx.credentials.exceptions.GetCredentialUnsupportedException",
		"-keep class androidx.credentials.exceptions.GetCredentialProviderConfigurationException",
		"-keep class com.google.android.libraries.identity.googleid.GetGoogleIdOption$Builder",
		"-keep class com.google.android.libraries.identity.googleid.GoogleIdTokenCredential",
	} {
		if !strings.Contains(pro, keep) {
			t.Errorf("runtime/play-review.pro missing keep rule %q", keep)
		}
	}
}

func TestReadEnvironmentGoogleSignInCapability(t *testing.T) {
	buildEnvPayload := func(third byte, includeEighth bool, eighth byte) []byte {
		var w writer
		w.points(0) // safeArea top, right, bottom, left
		w.points(0)
		w.points(0)
		w.points(0)
		w.points(0) // keyboardHeight
		w.float(1)  // fontScale
		w.float(2)  // pixelRatio
		w.byte(0)   // flags
		w.byte(0)   // more
		w.byte(0)   // idiom
		w.str("en-US")
		w.str("Pixel")
		w.str("Google Pixel")
		w.points(56)
		w.points(112)
		w.u32(35) // SDK_INT
		w.byte(1) // thermal
		w.byte(1) // lowPower
		w.byte(1) // firstDayOfWeek
		w.str("h12")
		w.str("metric")
		w.str("celsius")
		w.str("US")
		w.byte(third)
		w.byte(0) // no display
		w.str("") // openedURL
		w.byte(0) // fourth
		w.byte(0) // fifth
		w.byte(0) // interfaceOrientation
		w.byte(0) // a11y
		w.byte(0) // otherAudioPlaying
		w.byte(0) // sixth
		w.byte(0) // seventh
		w.byte(0) // dynamic colors none
		w.str("") // shortDatePattern
		if includeEighth {
			w.byte(eighth)
		}
		return w.buf
	}

	if env := readEnvironment(&reader{buf: buildEnvPayload(capExtendedMessages, false, 0)}); env.SignInWithGoogle {
		t.Error("legacy runtime without 8th capability byte: Env.SignInWithGoogle = true, want false")
	}
	if env := readEnvironment(&reader{buf: buildEnvPayload(capExtendedMessages, true, capClipboardWriteResult|capTreeOrder)}); env.SignInWithGoogle {
		t.Error("standalone APK without capGoogleSignIn: Env.SignInWithGoogle = true, want false")
	}
	if env := readEnvironment(&reader{buf: buildEnvPayload(0, true, capGoogleSignIn)}); env.SignInWithGoogle {
		t.Error("capGoogleSignIn without capExtendedMessages: Env.SignInWithGoogle = true, want false")
	}
	if env := readEnvironment(&reader{buf: buildEnvPayload(capExtendedMessages, true, capClipboardWriteResult|capGoogleSignIn)}); !env.SignInWithGoogle {
		t.Error("embedded runtime with capGoogleSignIn: Env.SignInWithGoogle = false, want true")
	}
}

func TestGoogleSignInWireRoundTrip(t *testing.T) {
	reqBytes, err := encodeGoogleSignInRequest(3, 19, &driver.GoogleSignInRequest{
		ServerClientID:             "123.apps.googleusercontent.com",
		Nonce:                      "deadbeef",
		FilterByAuthorizedAccounts: true,
		AutoSelectEnabled:          true,
		HostedDomainFilter:         "example.com",
	})
	if err != nil {
		t.Fatalf("encodeGoogleSignInRequest: %v", err)
	}
	for _, want := range []string{
		`"surface":3`,
		`"count":19`,
		`"serverClientId":"123.apps.googleusercontent.com"`,
		`"nonce":"deadbeef"`,
		`"filterByAuthorizedAccounts":true`,
		`"autoSelectEnabled":true`,
		`"hostedDomainFilter":"example.com"`,
	} {
		if !strings.Contains(string(reqBytes), want) {
			t.Errorf("encoded request missing %s: %s", want, reqBytes)
		}
	}

	if _, _, ok := decodeGoogleSignInReply([]byte("not json")); ok {
		t.Error("decodeGoogleSignInReply accepted malformed JSON")
	}

	surf, ev, ok := decodeGoogleSignInReply([]byte(`{"surface":3,"count":19,"id":"ada@example.com","idToken":"jwt.123","displayName":"Ada Lovelace","givenName":"Ada","familyName":"Lovelace","profilePictureUri":"https://example.com/a.png","phoneNumber":"+15550100"}`))
	if !ok || surf != 3 || ev.Kind != driver.EventSignInWithGoogle || ev.Count != 19 {
		t.Fatalf("decode = surf:%d ev:%+v ok:%v", surf, ev, ok)
	}
	ans, _ := ev.Data.(*driver.GoogleSignInAnswer)
	wantCred := driver.GoogleCredential{
		ID:                "ada@example.com",
		IDToken:           "jwt.123",
		DisplayName:       "Ada Lovelace",
		GivenName:         "Ada",
		FamilyName:        "Lovelace",
		ProfilePictureURI: "https://example.com/a.png",
		PhoneNumber:       "+15550100",
	}
	if ans == nil || ans.Error != "" || ans.Credential == nil || *ans.Credential != wantCred {
		t.Fatalf("decoded answer = %+v, want %+v", ans, wantCred)
	}

	surf, ev, ok = decodeGoogleSignInReply([]byte(`{"surface":0,"count":2,"error":"noCredentials","message":"none available"}`))
	if !ok || surf != 0 || ev.Count != 2 {
		t.Fatalf("error decode = surf:%d ev:%+v ok:%v", surf, ev, ok)
	}
	ans, _ = ev.Data.(*driver.GoogleSignInAnswer)
	if ans == nil || ans.Credential != nil || ans.Error != driver.GoogleSignInNoCredentials || ans.Message != "none available" {
		t.Fatalf("decoded error answer = %+v", ans)
	}
}

func TestGoogleSignInJava(t *testing.T) {
	javac, java := androidJDK(t)
	baseDir := t.TempDir()
	credManDir := t.TempDir()

	collect := func(root string, extra ...string) []string {
		t.Helper()
		files := append([]string(nil), extra...)
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() && filepath.Ext(path) == ".java" {
				files = append(files, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}

	// Phase 1: compile GoogleSignIn + NsgoGoogleSignInBridge with ZERO androidx.credentials / googleid classes on classpath.
	baseSources := collect(
		filepath.Join("testdata", "googlesignin", "base"),
		filepath.Join("java", "dev", "oneo", "nsgo", "NsgoGoogleSignInBridge.java"),
		filepath.Join("java", "dev", "oneo", "nsgo", "GoogleSignIn.java"),
	)
	if out, err := exec.CommandContext(t.Context(), javac, append([]string{"-encoding", "UTF-8", "-d", baseDir}, baseSources...)...).CombinedOutput(); err != nil {
		t.Fatalf("javac base: %v\n%s", err, out)
	}

	type testStep struct {
		mode    string
		surface uint32
		count   uint32
		req     driver.GoogleSignInRequest
	}
	runHarness := func(cp, mainClass string, steps []testStep) map[uint32]struct {
		surface uint32
		ans     driver.GoogleSignInAnswer
	} {
		t.Helper()
		var stdin bytes.Buffer
		for _, st := range steps {
			payload, err := encodeGoogleSignInRequest(st.surface, st.count, &st.req)
			if err != nil {
				t.Fatalf("encode step %d: %v", st.count, err)
			}
			stdin.WriteString(st.mode)
			stdin.WriteByte('\t')
			stdin.Write(payload)
			stdin.WriteByte('\n')
		}
		cmd := exec.CommandContext(t.Context(), java, "-cp", cp, mainClass)
		cmd.Stdin = &stdin
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s failed: %v\n%s", mainClass, err, out)
		}
		lines := nonEmptyLines(string(out))
		if len(lines) != len(steps) {
			t.Fatalf("%s: got %d lines, want %d:\n%s", mainClass, len(lines), len(steps), out)
		}
		replies := map[uint32]struct {
			surface uint32
			ans     driver.GoogleSignInAnswer
		}{}
		for _, line := range lines {
			surf, ev, ok := decodeGoogleSignInReply([]byte(line))
			if !ok || ev.Kind != driver.EventSignInWithGoogle {
				t.Fatalf("bad reply line %q: surf=%d ev=%+v ok=%v", line, surf, ev, ok)
			}
			ans, _ := ev.Data.(*driver.GoogleSignInAnswer)
			if ans == nil {
				t.Fatalf("nil GoogleSignInAnswer for %q", line)
			}
			if _, dup := replies[ev.Count]; dup {
				t.Fatalf("duplicate reply for count %d", ev.Count)
			}
			replies[ev.Count] = struct {
				surface uint32
				ans     driver.GoogleSignInAnswer
			}{surface: surf, ans: *ans}
		}
		return replies
	}

	baseSteps := []testStep{
		// 1: Standalone / no SDK & no bridge -> unavailable cleanly.
		{mode: "none", surface: 0, count: 1, req: driver.GoogleSignInRequest{ServerClientID: "123.apps.googleusercontent.com"}},
		// 2: Empty serverClientId -> failed before touching bridge or SDK.
		{mode: "none", surface: 0, count: 2, req: driver.GoogleSignInRequest{ServerClientID: "  "}},
		// 3: Custom bridge on overlay surface 7 -> full credential + duplicate callback suppressed.
		{mode: "bridge", surface: 7, count: 3, req: driver.GoogleSignInRequest{ServerClientID: "bridge-ok", Nonce: "n1"}},
		// 4: Custom bridge cancel.
		{mode: "bridge", surface: 0, count: 4, req: driver.GoogleSignInRequest{ServerClientID: "bridge-cancel"}},
		// 5: Custom bridge noCredentials.
		{mode: "bridge", surface: 0, count: 5, req: driver.GoogleSignInRequest{ServerClientID: "bridge-no-creds"}},
		// 6: Custom bridge unavailable.
		{mode: "bridge", surface: 0, count: 6, req: driver.GoogleSignInRequest{ServerClientID: "bridge-unavail"}},
		// 7: Custom bridge unknown error code -> normalized to failed.
		{mode: "bridge", surface: 0, count: 7, req: driver.GoogleSignInRequest{ServerClientID: "bridge-unknown-code"}},
		// 8: Custom bridge empty ID token -> rejected as failed.
		{mode: "bridge", surface: 0, count: 8, req: driver.GoogleSignInRequest{ServerClientID: "bridge-empty-token"}},
		// 9: Custom bridge synchronous exception -> caught as failed.
		{mode: "bridge", surface: 0, count: 9, req: driver.GoogleSignInRequest{ServerClientID: "bridge-throw"}},
	}
	baseReplies := runHarness(baseDir, "dev.oneo.nsgo.GoogleSignInBaseCheck", baseSteps)

	if r := baseReplies[1]; r.ans.Error != driver.GoogleSignInUnavailable {
		t.Errorf("base step 1 (no SDK): got %+v, want unavailable", r)
	}
	if r := baseReplies[2]; r.ans.Error != driver.GoogleSignInFailed || !strings.Contains(r.ans.Message, "server client ID") {
		t.Errorf("base step 2 (empty client ID): got %+v", r)
	}
	wantBridgeCred := &driver.GoogleCredential{
		ID:                "ada@example.com",
		IDToken:           "jwt-bridge-overlay-n1",
		DisplayName:       "Ada Lovelace",
		GivenName:         "Ada",
		FamilyName:        "Lovelace",
		ProfilePictureURI: "https://example.com/ada.png",
		PhoneNumber:       "+15550100",
	}
	if r := baseReplies[3]; r.surface != 7 || r.ans.Error != "" || !reflect.DeepEqual(r.ans.Credential, wantBridgeCred) {
		t.Errorf("base step 3 (bridge ok):\n got: %+v\nwant: %+v", r, wantBridgeCred)
	}
	if r := baseReplies[4]; r.ans.Error != driver.GoogleSignInCancelled {
		t.Errorf("base step 4 (bridge cancel): got %+v", r)
	}
	if r := baseReplies[5]; r.ans.Error != driver.GoogleSignInNoCredentials || r.ans.Message != "no authorized accounts" {
		t.Errorf("base step 5 (bridge noCredentials): got %+v", r)
	}
	if r := baseReplies[6]; r.ans.Error != driver.GoogleSignInUnavailable || r.ans.Message != "disabled by policy" {
		t.Errorf("base step 6 (bridge unavailable): got %+v", r)
	}
	if r := baseReplies[7]; r.ans.Error != driver.GoogleSignInFailed || r.ans.Message != "custom error" {
		t.Errorf("base step 7 (bridge unknown error): got %+v", r)
	}
	if r := baseReplies[8]; r.ans.Error != driver.GoogleSignInFailed || !strings.Contains(r.ans.Message, "missing ID token") {
		t.Errorf("base step 8 (bridge empty token): got %+v", r)
	}
	if r := baseReplies[9]; r.ans.Error != driver.GoogleSignInFailed || !strings.Contains(r.ans.Message, "bridge exploded") {
		t.Errorf("base step 9 (bridge throw): got %+v", r)
	}

	// Phase 2: compile fake androidx.credentials + googleid classes separately and exercise full reflection path.
	credManSources := collect(filepath.Join("testdata", "googlesignin", "credman"))
	if out, err := exec.CommandContext(t.Context(), javac, append([]string{"-encoding", "UTF-8", "-cp", baseDir, "-d", credManDir}, credManSources...)...).CombinedOutput(); err != nil {
		t.Fatalf("javac credman: %v\n%s", err, out)
	}
	cp := baseDir + string(os.PathListSeparator) + credManDir

	credManSteps := []testStep{
		// 1: CustomCredential + GoogleIdTokenCredential.createFrom(Bundle) with all GetGoogleIdOption fields on surface 7.
		{mode: "reflect", surface: 7, count: 1, req: driver.GoogleSignInRequest{
			ServerClientID:             "credman-custom-bundle",
			Nonce:                      "hash-abc",
			FilterByAuthorizedAccounts: true,
			AutoSelectEnabled:          true,
			HostedDomainFilter:         "example.com",
		}},
		// 2: Direct GoogleIdTokenCredential subclass with default options on surface 0.
		{mode: "reflect", surface: 0, count: 2, req: driver.GoogleSignInRequest{ServerClientID: "credman-direct-subclass"}},
		// 3: GetCredentialCancellationException -> cancelled with empty message.
		{mode: "reflect", surface: 0, count: 3, req: driver.GoogleSignInRequest{ServerClientID: "credman-cancel"}},
		// 4: NoCredentialException -> noCredentials with message.
		{mode: "reflect", surface: 0, count: 4, req: driver.GoogleSignInRequest{ServerClientID: "credman-no-creds"}},
		// 5: GetCredentialUnsupportedException -> unavailable with message.
		{mode: "reflect", surface: 0, count: 5, req: driver.GoogleSignInRequest{ServerClientID: "credman-unsupported"}},
		// 6: GetCredentialProviderConfigurationException -> unavailable with message.
		{mode: "reflect", surface: 0, count: 6, req: driver.GoogleSignInRequest{ServerClientID: "credman-provider-missing"}},
		// 7: GetCredentialUnknownException -> failed with message.
		{mode: "reflect", surface: 0, count: 7, req: driver.GoogleSignInRequest{ServerClientID: "credman-unknown"}},
		// 8: Unexpected credential type -> failed.
		{mode: "reflect", surface: 0, count: 8, req: driver.GoogleSignInRequest{ServerClientID: "credman-wrong-type"}},
		// 9: GoogleIdTokenParsingException from malformed bundle -> failed.
		{mode: "reflect", surface: 0, count: 9, req: driver.GoogleSignInRequest{ServerClientID: "credman-bad-bundle"}},
		// 10: Missing Activity (surface 99) -> failed ("no active Activity").
		{mode: "reflect", surface: 99, count: 10, req: driver.GoogleSignInRequest{ServerClientID: "credman-direct-subclass"}},
		// 11: Custom NsgoGoogleSignInBridge takes precedence over reflection when installed.
		{mode: "override", surface: 0, count: 11, req: driver.GoogleSignInRequest{ServerClientID: "credman-cancel"}},
	}
	credReplies := runHarness(cp, "dev.oneo.nsgo.GoogleSignInCredManCheck", credManSteps)

	wantCustom := &driver.GoogleCredential{
		ID:                "ada@example.com",
		IDToken:           "jwt-custom-overlay",
		DisplayName:       "Ada Lovelace",
		GivenName:         "Ada",
		FamilyName:        "Lovelace",
		ProfilePictureURI: "https://lh3.googleusercontent.com/ada",
		PhoneNumber:       "+15550199",
	}
	if r := credReplies[1]; r.surface != 7 || r.ans.Error != "" || !reflect.DeepEqual(r.ans.Credential, wantCustom) {
		t.Errorf("credman step 1 (custom bundle):\n got: %+v\nwant: %+v", r, wantCustom)
	}
	wantDirect := &driver.GoogleCredential{
		ID:          "grace@example.com",
		IDToken:     "jwt-direct-main",
		DisplayName: "Grace Hopper",
	}
	if r := credReplies[2]; r.surface != 0 || r.ans.Error != "" || !reflect.DeepEqual(r.ans.Credential, wantDirect) {
		t.Errorf("credman step 2 (direct subclass):\n got: %+v\nwant: %+v", r, wantDirect)
	}
	if r := credReplies[3]; r.ans.Error != driver.GoogleSignInCancelled || r.ans.Message != "" {
		t.Errorf("credman step 3 (cancel): got %+v", r)
	}
	if r := credReplies[4]; r.ans.Error != driver.GoogleSignInNoCredentials || r.ans.Message != "no Google accounts available" {
		t.Errorf("credman step 4 (noCredentials): got %+v", r)
	}
	if r := credReplies[5]; r.ans.Error != driver.GoogleSignInUnavailable || r.ans.Message != "credential manager unsupported" {
		t.Errorf("credman step 5 (unsupported): got %+v", r)
	}
	if r := credReplies[6]; r.ans.Error != driver.GoogleSignInUnavailable || r.ans.Message != "missing credentials-play-services-auth" {
		t.Errorf("credman step 6 (provider missing): got %+v", r)
	}
	if r := credReplies[7]; r.ans.Error != driver.GoogleSignInFailed || r.ans.Message != "network timeout" {
		t.Errorf("credman step 7 (unknown): got %+v", r)
	}
	if r := credReplies[8]; r.ans.Error != driver.GoogleSignInFailed || !strings.Contains(r.ans.Message, "unexpected credential type") {
		t.Errorf("credman step 8 (wrong type): got %+v", r)
	}
	if r := credReplies[9]; r.ans.Error != driver.GoogleSignInFailed || !strings.Contains(r.ans.Message, "missing id or idToken") {
		t.Errorf("credman step 9 (bad bundle): got %+v", r)
	}
	if r := credReplies[10]; r.ans.Error != driver.GoogleSignInFailed || !strings.Contains(r.ans.Message, "no active Activity") {
		t.Errorf("credman step 10 (no activity): got %+v", r)
	}
	if r := credReplies[11]; r.ans.Error != "" || r.ans.Credential == nil || r.ans.Credential.IDToken != "jwt-override" {
		t.Errorf("credman step 11 (bridge precedence): got %+v", r)
	}
}

func TestGoogleSignInEngineLifecycle(t *testing.T) {
	runJavaEngineCheck(t, "GoogleSignInLifecycleCheck")
}
