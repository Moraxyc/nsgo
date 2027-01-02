//go:build linux && !android

package linux

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ebitengine/purego"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The Secret portal (org.freedesktop.portal.Secret) gives an app a user secret
// that is shared across its sandboxes and that a sandboxed app (Flatpak, Snap)
// can read where the session bus's Secret Service is not reachable. NSGo takes
// that secret to key a file in the app's own config directory, encrypted with
// AES-256-GCM, so a sandboxed app keeps its secrets without the Secret Service.
const (
	portalSecretIface = "org.freedesktop.portal.Secret"
	portalSecretPath  = "/org/freedesktop/portal/desktop"
	portalSecretFile  = "secrets.portal"
)

// portalSecretStore keeps secrets in a file encrypted with the portal's app secret.
type portalSecretStore struct {
	// appID is the app ID the portal scopes the secret by, "" for the app's own.
	appID string
	// dir is where the encrypted file lives; "" means the app's config directory.
	dir string
}

// portalSecretKey asks the Secret portal for the app's secret and returns the 32-byte key it derives.
//
// RetrieveSecret takes (h a{sv}): the h is the writable end of a pipe the portal
// writes the secret into, and a{sv} holds the handle_token. It answers the
// Request object path; Request::Response reports how the request ended. The
// secret is read from the pipe after a successful response.
//
// It waits on the calling goroutine, which is not the GTK thread, for
// portalSecretTimeout at most.
func portalSecretKey(bus uintptr, appID string) (key []byte, err error) {
	if bus == 0 {
		return nil, fmt.Errorf("secret portal: no session bus: %w", driver.ErrNoSecretStore)
	}
	bindPortalSecret()
	withOwnMainContext(func(context uintptr) { key, err = portalSecretKeyOn(context, bus, appID) })
	return key, err
}

// portalSecretKeyOn is portalSecretKey with context as the thread's default main context, which the response arrives on.
func portalSecretKeyOn(context, bus uintptr, appID string) ([]byte, error) {
	token := portalToken("nsgo_secret")
	options := portalVariant("a{sv}", "{'handle_token': <"+portalQuote(token)+">}")
	if options == 0 {
		return nil, errors.New("secret portal: could not build the request options")
	}

	// The portal writes the secret to the pipe's write end; this process keeps
	// the read end.
	var pipe [2]int
	if err := syscall.Pipe2(pipe[:], syscall.O_CLOEXEC); err != nil {
		gVariantUnref(options)
		return nil, fmt.Errorf("secret portal: creating the secret pipe: %w", err)
	}
	readFile := os.NewFile(uintptr(pipe[0]), "portal-secret")
	defer readFile.Close()

	fdList := gUnixFDListNew()
	if fdList == 0 {
		syscall.Close(int(pipe[1]))
		gVariantUnref(options)
		return nil, errors.New("secret portal: could not make a file descriptor list")
	}
	releaseFDList := func() {
		if fdList != 0 {
			gObjectUnref(fdList)
			fdList = 0
		}
	}
	defer releaseFDList()
	var idxErr uintptr
	idx := gUnixFDListAppend(fdList, int32(pipe[1]), &idxErr)
	// The fd list holds its own reference to the write end.
	syscall.Close(int(pipe[1]))
	if idxErr != 0 {
		gErrorFree(idxErr)
		gVariantUnref(options)
		return nil, errors.New("secret portal: could not pass the secret pipe")
	}
	// g_variant_new_tuple sinks floating references; take a reference to each
	// argument first, as the other portal calls do, and release them after.
	args := []uintptr{gVariantNewHandle(idx), options}
	ok := true
	for i, arg := range args {
		if arg == 0 {
			ok = false
			continue
		}
		args[i] = gVariantTakeRef(arg)
	}
	defer func() {
		for _, arg := range args {
			gVariantUnrefNonZero(arg)
		}
	}()
	if !ok {
		return nil, errors.New("secret portal: could not build the RetrieveSecret arguments")
	}
	params := gVariantNewTuple(&args[0], uintptr(len(args)))

	response := &portalSecretAnswer{}
	id := portalSecretID.Add(1)
	portalSecretAnswers.Store(id, response)
	defer portalSecretAnswers.Delete(id)

	// Subscribe before calling so a fast portal answer cannot be missed.
	awaited := portalRequestPathForSender(goString(gDBusConnectionGetUniqueName(bus)), token)
	sub := gDBusConnectionSignalSubscribe(bus, cstr(globalShortcutName), cstr(portalRequestIface), cstr("Response"),
		cstr(awaited), nil, 0, portalSecretResponseCB(), id, 0)
	if sub == 0 {
		gVariantUnref(gVariantTakeRef(params))
		return nil, errors.New("secret portal: could not subscribe to the response")
	}

	// The D-Bus call takes ownership of the floating tuple; do not unref it.
	var gerr uintptr
	reply := gDBusConnectionCallWithUnixFDListSync(bus, cstr(globalShortcutName), cstr(portalSecretPath),
		cstr(portalSecretIface), cstr("RetrieveSecret"), params, 0, 0, -1, fdList, nil, 0, &gerr)
	// Release our dup of the write end now so ReadAll sees EOF once the portal closes its copy.
	releaseFDList()
	if gerr != 0 {
		gDBusConnectionSignalUnsubscribe(bus, sub)
		defer gErrorFree(gerr)
		return nil, portalSecretCallError(gerr)
	}
	if reply == 0 {
		gDBusConnectionSignalUnsubscribe(bus, sub)
		return nil, errors.New("secret portal: RetrieveSecret answered nothing")
	}
	request := portalTupleText(reply, 0)
	gVariantUnref(reply)
	if request != "" && request != awaited {
		gDBusConnectionSignalUnsubscribe(bus, sub)
		sub = gDBusConnectionSignalSubscribe(bus, cstr(globalShortcutName), cstr(portalRequestIface), cstr("Response"),
			cstr(request), nil, 0, portalSecretResponseCB(), id, 0)
		if sub == 0 {
			return nil, errors.New("secret portal: could not subscribe to the response")
		}
	}

	// Iterating context runs the signal callback; the timer ends an iteration no signal does.
	var expired atomic.Bool
	woken := make(chan struct{})
	timer := time.AfterFunc(portalSecretTimeout, func() {
		defer close(woken)
		expired.Store(true)
		gMainContextWakeup(context)
	})
	for !response.done && !expired.Load() {
		gMainContextIteration(context, 1)
	}
	if !timer.Stop() {
		<-woken // context must outlive the timer's call
	}
	gDBusConnectionSignalUnsubscribe(bus, sub)
	if !response.done {
		return nil, errors.New("secret portal: timed out waiting for the secret")
	}
	if response.code != portalResponseSuccess {
		return nil, fmt.Errorf("secret portal: RetrieveSecret response code %d", response.code)
	}

	secret, err := io.ReadAll(readFile)
	if err != nil {
		return nil, err
	}
	if len(secret) == 0 {
		return nil, errors.New("secret portal: the app secret is empty")
	}
	sum := sha256.Sum256(secret)
	return sum[:], nil
}

// A running portal can lack the Secret interface. Only the remote error
// name establishes that it is missing, even if a denial quotes that name.
func portalSecretCallError(gerr uintptr) error {
	name := gDBusErrorGetRemoteError(gerr)
	defer gFree(name)
	switch goString(name) {
	case "org.freedesktop.DBus.Error.ServiceUnknown",
		"org.freedesktop.DBus.Error.NameHasNoOwner",
		"org.freedesktop.DBus.Error.UnknownObject",
		"org.freedesktop.DBus.Error.UnknownInterface",
		"org.freedesktop.DBus.Error.UnknownMethod":
		return fmt.Errorf("secret portal: RetrieveSecret: %s: %w", gErrorMessage(gerr), driver.ErrNoSecretStore)
	}
	return fmt.Errorf("secret portal: RetrieveSecret: %s", gErrorMessage(gerr))
}

// portalSecretResponseCB listens for the Request::Response of a RetrieveSecret
// call and records its response code in the portalSecretAnswer data names.
var portalSecretResponseCB = sync.OnceValue(func() uintptr {
	return purego.NewCallback(portalSecretResponse)
})

func portalSecretResponse(conn, sender, path, iface, signal, params, data uintptr) {
	code := uint32(portalResponseOther)
	if params != 0 && gVariantNChildren(params) >= 1 {
		code = portalTupleUint32(params, 0)
	}
	if answer, ok := portalSecretAnswers.Load(data); ok {
		*answer.(*portalSecretAnswer) = portalSecretAnswer{done: true, code: code}
	}
}

// portalSecretAnswer is how a RetrieveSecret request ended. Only the thread that waits for it uses it, as that runs the callback too.
type portalSecretAnswer struct {
	done bool
	code uint32
}

var (
	portalSecretAnswers  sync.Map // of *portalSecretAnswer by the uintptr their subscription carries
	portalSecretID       atomic.Uintptr
	portalSecretTimeout  = 2 * time.Minute
	bindPortalSecretOnce sync.Once

	gDBusErrorGetRemoteError func(err uintptr) uintptr
)

func bindPortalSecret() {
	bindPortalSecretOnce.Do(func() {
		bindShare()
		bindSecrets()
		purego.RegisterLibFunc(&gDBusErrorGetRemoteError, gioLib, "g_dbus_error_get_remote_error")
	})
}

// portalSecretDir is where the app's encrypted secrets live: its config
// directory, which XDG_CONFIG_HOME or ~/.config names with the app's ID.
func portalSecretDir(appID string) (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(os.Getenv("HOME"), ".config")
	}
	if base == "" {
		return "", errors.New("secret portal: no config directory")
	}
	if appID == "" {
		appID = "default"
	}
	return filepath.Join(base, appID), nil
}

func (s portalSecretStore) file() (string, error) {
	dir := s.dir
	if dir == "" {
		var err error
		if dir, err = portalSecretDir(s.appID); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, portalSecretFile), nil
}

func (s portalSecretStore) load(bus uintptr) (map[string]string, []byte, error) {
	key, err := portalSecretKey(bus, s.appID)
	if err != nil {
		return nil, nil, err
	}
	path, err := s.file()
	if err != nil {
		return nil, nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, key, nil
	}
	if err != nil {
		return nil, nil, err
	}
	aead, err := portalSecretAEAD(key)
	if err != nil {
		return nil, nil, err
	}
	plain, err := portalSecretOpen(aead, raw)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]string{}
	for len(plain) > 0 {
		k, rest, err := portalSecretField(plain)
		if err != nil {
			return nil, nil, err
		}
		v, rest, err := portalSecretField(rest)
		if err != nil {
			return nil, nil, err
		}
		out[string(k)] = string(v)
		plain = rest
	}
	return out, key, nil
}

func portalSecretOpen(aead cipher.AEAD, raw []byte) ([]byte, error) {
	if len(raw) < aead.NonceSize() {
		return nil, errors.New("secret portal: the secret file is corrupt")
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], nil)
	if err != nil {
		return nil, fmt.Errorf("secret portal: the secret file does not decrypt: %w", err)
	}
	return plain, nil
}

// portalSecretField takes one length-prefixed field off plain.
func portalSecretField(plain []byte) ([]byte, []byte, error) {
	if len(plain) < 4 {
		return nil, nil, errors.New("secret portal: the secret file is corrupt")
	}
	n := int(binary.BigEndian.Uint32(plain[:4]))
	if n < 0 || n > len(plain)-4 {
		return nil, nil, errors.New("secret portal: the secret file is corrupt")
	}
	return plain[4 : 4+n], plain[4+n:], nil
}

func portalSecretAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s portalSecretStore) save(items map[string]string, key []byte) error {
	path, err := s.file()
	if err != nil {
		return err
	}
	var plain []byte
	for k, v := range items {
		for _, f := range [][]byte{[]byte(k), []byte(v)} {
			var head [4]byte
			binary.BigEndian.PutUint32(head[:], uint32(len(f)))
			plain = append(plain, head[:]...)
			plain = append(plain, f...)
		}
	}
	aead, err := portalSecretAEAD(key)
	if err != nil {
		return err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	raw := aead.Seal(nonce, nonce, plain, nil)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func portalSecretKeyOf(item driver.SecretItem) string {
	return item.Service + "\x00" + item.Account
}

func (s portalSecretStore) ReadSecret(item driver.SecretItem) (string, bool, error) {
	items, _, err := s.load(portalBus(s.appID))
	if err != nil {
		return "", false, err
	}
	v, ok := items[portalSecretKeyOf(item)]
	return v, ok, nil
}

func (s portalSecretStore) WriteSecret(item driver.SecretItem, value string) error {
	bus := portalBus(s.appID)
	items, key, err := s.load(bus)
	if err != nil {
		return err
	}
	items[portalSecretKeyOf(item)] = value
	return s.save(items, key)
}

func (s portalSecretStore) DeleteSecret(item driver.SecretItem) error {
	bus := portalBus(s.appID)
	items, key, err := s.load(bus)
	if err != nil {
		return err
	}
	delete(items, portalSecretKeyOf(item))
	return s.save(items, key)
}

func (s portalSecretStore) DescribeSecretBackend(driver.SecretItem) driver.SecretBackend {
	return driver.SecretBackend{
		Kind:      driver.SecretBackendFreedesktopSecretPortal,
		Name:      "XDG Desktop Portal Secret",
		Available: true,
	}
}

// secretStore picks the backend that works in the running session.
type secretStore struct {
	appID string
}

func (s secretStore) portal() portalSecretStore { return portalSecretStore{appID: s.appID} }

func (s secretStore) inSandbox() bool {
	sb := currentLinuxSandbox(s.appID)
	return sb.kind != linuxSandboxNone
}

func (s secretStore) store() driver.SecretStore {
	if s.inSandbox() {
		return s.portal()
	}
	return secretService{}
}

func (s secretStore) ReadSecret(item driver.SecretItem) (string, bool, error) {
	v, ok, err := s.store().ReadSecret(item)
	if err == nil || !errors.Is(err, driver.ErrNoSecretStore) {
		return v, ok, err
	}
	if s.inSandbox() {
		return secretService{}.ReadSecret(item)
	}
	return s.portal().ReadSecret(item)
}

func (s secretStore) WriteSecret(item driver.SecretItem, value string) error {
	err := s.store().WriteSecret(item, value)
	if err == nil || !errors.Is(err, driver.ErrNoSecretStore) {
		return err
	}
	if s.inSandbox() {
		return secretService{}.WriteSecret(item, value)
	}
	return s.portal().WriteSecret(item, value)
}

func (s secretStore) DeleteSecret(item driver.SecretItem) error {
	err := s.store().DeleteSecret(item)
	if err == nil || !errors.Is(err, driver.ErrNoSecretStore) {
		return err
	}
	if s.inSandbox() {
		return secretService{}.DeleteSecret(item)
	}
	return s.portal().DeleteSecret(item)
}

// secretPortalAvailable says whether the session's portal exposes the Secret
// interface, without prompting: the portal's own object carries the interface
// only when the provider implements it.
func secretPortalAvailable() bool {
	bindSecrets()
	bus := sessionBus()
	if bus == 0 {
		return false
	}
	reply, err := secretProbeCall(bus, globalShortcutName, portalSecretPath, "org.freedesktop.DBus.Introspectable", "Introspect")
	if err != nil {
		return false
	}
	defer gVariantUnref(reply)
	if gVariantNChildren(reply) < 1 {
		return false
	}
	child := gVariantGetChildValue(reply, 0)
	defer gVariantUnref(child)
	return strings.Contains(goString(gVariantGetString(child, 0)), portalSecretIface)
}

// DescribeSecretBackend reports the backend the session uses without
// prompting: inside a sandbox the portal, as that is what keeps the secrets
// there; elsewhere the keyring while it answers, the portal otherwise.
func (s secretStore) DescribeSecretBackend(item driver.SecretItem) driver.SecretBackend {
	if s.inSandbox() {
		b := s.portal().DescribeSecretBackend(item)
		b.Available = secretPortalAvailable()
		return b
	}
	if b := (secretService{}).DescribeSecretBackend(item); b.Available {
		return b
	}
	p := s.portal().DescribeSecretBackend(item)
	p.Available = secretPortalAvailable()
	return p
}
