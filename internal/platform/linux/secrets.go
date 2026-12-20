//go:build linux && !android

package linux

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// secretService keeps an app's secrets as items of the Secret Service, org.freedesktop.secrets on the session bus, which GNOME Keyring and KWallet serve, over GDBus: an item of the default collection with the service and account attributes and libsecret's generic schema, labeled with the service, as keytar and libsecret's secret-tool keep them, so an app keeps reading what they wrote. Values cross the bus in a plain session, as the bus is the user's own. A locked collection or item is unlocked with the service's prompt, whose answer the main loop hears. Without a Secret Service the calls fail with driver.ErrNoSecretStore. Linux has no access groups or accessibility, which it ignores.
type secretService struct{}

const (
	secretName            = "org.freedesktop.secrets"
	secretPath            = "/org/freedesktop/secrets"
	secretServiceIface    = "org.freedesktop.Secret.Service"
	secretItemIface       = "org.freedesktop.Secret.Item"
	secretCollectionIface = "org.freedesktop.Secret.Collection"
	secretPromptIface     = "org.freedesktop.Secret.Prompt"
	// secretPromptWait is how long a prompt may wait for the user.
	secretPromptWait = 2 * time.Minute
	// secretProbeTimeout bounds read-only backend discovery calls in milliseconds.
	secretProbeTimeout = 1500
)

var (
	gVariantGetFixedArray func(v uintptr, n *uintptr, elementSize uintptr) uintptr
	gVariantGetBool       func(v uintptr) int32
	bindSecrets           = sync.OnceFunc(func() {
		trayBind()
		bindGlobalHotKeys()
		bindInputSources()
		purego.RegisterLibFunc(&gVariantGetFixedArray, glibLib, "g_variant_get_fixed_array")
		purego.RegisterLibFunc(&gVariantGetBool, glibLib, "g_variant_get_boolean")
	})
)

// secrets serves one request at a time, through the session it opened, "" until it opens one.
var secrets struct {
	mu      sync.Mutex
	session string
}

// secretCall calls a method of the Secret Service, waiting as long as the bus lets it, as unlocking may; a service the bus has none of is driver.ErrNoSecretStore.
func secretCall(bus uintptr, path, iface, method string, args ...uintptr) (uintptr, error) {
	var params uintptr
	if len(args) > 0 {
		params = gVariantNewTuple(&args[0], uintptr(len(args)))
	} else {
		params = gVariantNewTuple(nil, 0)
	}
	var gerr uintptr
	reply := gDBusConnectionCallSync(bus, cstr(secretName), cstr(path), cstr(iface), cstr(method), params, 0, 0, -1, 0, &gerr)
	if gerr != 0 {
		defer gErrorFree(gerr)
		msg := goString((*gError)(cPointer(gerr)).message)
		if strings.Contains(msg, "org.freedesktop.DBus.Error.ServiceUnknown") || strings.Contains(msg, "org.freedesktop.DBus.Error.NameHasNoOwner") {
			return 0, fmt.Errorf("secret service: %s: %w", msg, driver.ErrNoSecretStore)
		}
		return 0, fmt.Errorf("secret service: %s.%s: %s", iface, method, msg)
	}
	return reply, nil
}

// secretChildPath is the object path child i of a tuple holds, "" without one.
func secretChildPath(tuple uintptr, i int) string {
	child := gVariantGetChildValue(tuple, uintptr(i))
	defer gVariantUnref(child)
	if t := goString(gVariantGetTypeString(child)); t != "o" {
		return ""
	}
	return goString(gVariantGetString(child, 0))
}

// secretChildPaths are the object paths of the array that child i of a tuple is.
func secretChildPaths(tuple uintptr, i int) []string {
	child := gVariantGetChildValue(tuple, uintptr(i))
	defer gVariantUnref(child)
	n := int(gVariantNChildren(child))
	paths := make([]string, 0, n)
	for j := range n {
		p := gVariantGetChildValue(child, uintptr(j))
		paths = append(paths, goString(gVariantGetString(p, 0)))
		gVariantUnref(p)
	}
	return paths
}

// secretBytes is a new floating ay of b.
func secretBytes(b []byte) uintptr {
	y := gVariantTypeNew(cstr("y"))
	defer gVariantTypeFree(y)
	if len(b) == 0 {
		var none byte
		return gVariantNewFixedArray(y, unsafe.Pointer(&none), 0, 1)
	}
	return gVariantNewFixedArray(y, unsafe.Pointer(&b[0]), uintptr(len(b)), 1)
}

// secretAttributes is a new floating a{ss} of item's attributes: its service and account, and libsecret's schema when written, as a search finds what was written without it too.
func secretAttributes(item driver.SecretItem, written bool) uintptr {
	str := func(s string) uintptr { return gVariantNewString(cstr(s)) }
	entries := []uintptr{
		gVariantNewDictEntry(str("service"), str(item.Service)),
		gVariantNewDictEntry(str("account"), str(item.Account)),
	}
	if written {
		entries = append(entries, gVariantNewDictEntry(str("xdg:schema"), str("org.freedesktop.Secret.Generic")))
	}
	t := gVariantTypeNew(cstr("{ss}"))
	defer gVariantTypeFree(t)
	return gVariantNewArray(t, &entries[0], uintptr(len(entries)))
}

// secretSession returns the plain session, opening it first. The caller holds secrets.mu.
func secretSession(bus uintptr) (string, error) {
	if secrets.session != "" {
		return secrets.session, nil
	}
	reply, err := secretCall(bus, secretPath, secretServiceIface, "OpenSession",
		gVariantNewString(cstr("plain")), gVariantNewVariant(gVariantNewString(cstr(""))))
	if err != nil {
		return "", err
	}
	defer gVariantUnref(reply)
	secrets.session = secretChildPath(reply, 1)
	if secrets.session == "" {
		return "", errors.New("secret service: OpenSession answered no session")
	}
	return secrets.session, nil
}

// secretPrompts are the prompts waiting for their Completed signal, by path, which the main loop delivers; each hears whether the user dismissed it.
var secretPrompts struct {
	mu      sync.Mutex
	waiting map[string]chan bool
}

// secretPrompt shows the Secret Service's prompt at path, unless it is "/", none, and waits for the user's answer.
func secretPrompt(bus uintptr, path string) error {
	if path == "" || path == "/" {
		return nil
	}
	done := make(chan bool, 1)
	secretPrompts.mu.Lock()
	if secretPrompts.waiting == nil {
		secretPrompts.waiting = map[string]chan bool{}
	}
	secretPrompts.waiting[path] = done
	secretPrompts.mu.Unlock()
	sub := gDBusConnectionSignalSubscribe(bus, cstr(secretName), cstr(secretPromptIface), cstr("Completed"), cstr(path), nil, 0, cbSecretPrompt, 0, 0)
	defer func() {
		gDBusConnectionSignalUnsubscribe(bus, sub)
		secretPrompts.mu.Lock()
		delete(secretPrompts.waiting, path)
		secretPrompts.mu.Unlock()
	}()
	reply, err := secretCall(bus, path, secretPromptIface, "Prompt", gVariantNewString(cstr("")))
	if err != nil {
		return err
	}
	gVariantUnref(reply)
	select {
	case dismissed := <-done:
		if dismissed {
			return errors.New("secret service: the user dismissed the prompt")
		}
		return nil
	case <-time.After(secretPromptWait):
		gVariantUnrefNonZero(dbusCall(bus, secretName, path, secretPromptIface, "Dismiss"))
		return errors.New("secret service: the prompt went unanswered")
	}
}

// secretPromptCompleted hears a prompt's Completed(dismissed, result), on the main thread.
func secretPromptCompleted(conn, sender, path, iface, signal, params, data uintptr) {
	dismissed := true
	if params != 0 {
		child := gVariantGetChildValue(params, 0)
		dismissed = gVariantGetBool(child) != 0
		gVariantUnref(child)
	}
	secretPrompts.mu.Lock()
	done := secretPrompts.waiting[goString(path)]
	secretPrompts.mu.Unlock()
	if done != nil {
		select {
		case done <- dismissed:
		default:
		}
	}
}

// secretUnlock unlocks objects, prompting the user where the service asks to.
func secretUnlock(bus uintptr, objects []string) error {
	if len(objects) == 0 {
		return nil
	}
	paths := make([]uintptr, len(objects))
	for i, o := range objects {
		paths[i] = gVariantNewObjectPath(cstr(o))
	}
	t := gVariantTypeNew(cstr("o"))
	array := gVariantNewArray(t, &paths[0], uintptr(len(paths)))
	gVariantTypeFree(t)
	reply, err := secretCall(bus, secretPath, secretServiceIface, "Unlock", array)
	if err != nil {
		return err
	}
	prompt := secretChildPath(reply, 1)
	gVariantUnref(reply)
	return secretPrompt(bus, prompt)
}

// secretFind returns the paths of the items named as item is, unlocking the locked ones.
func secretFind(bus uintptr, item driver.SecretItem) ([]string, error) {
	reply, err := secretCall(bus, secretPath, secretServiceIface, "SearchItems", secretAttributes(item, false))
	if err != nil {
		return nil, err
	}
	unlocked, locked := secretChildPaths(reply, 0), secretChildPaths(reply, 1)
	gVariantUnref(reply)
	if len(locked) > 0 {
		if err := secretUnlock(bus, locked); err != nil {
			return nil, err
		}
		unlocked = append(unlocked, locked...)
	}
	return unlocked, nil
}

// secretRun runs fn with the bus and the session, one request at a time; a failure forgets the session, which a restarted service no longer has.
func secretRun(fn func(bus uintptr, session string) error) error {
	bindSecrets()
	bus := sessionBus()
	if bus == 0 {
		return fmt.Errorf("secret service: no session bus: %w", driver.ErrNoSecretStore)
	}
	secrets.mu.Lock()
	defer secrets.mu.Unlock()
	session, err := secretSession(bus)
	if err == nil {
		err = fn(bus, session)
	}
	if err != nil {
		secrets.session = ""
	}
	return err
}

func (secretService) ReadSecret(item driver.SecretItem) (value string, ok bool, err error) {
	err = secretRun(func(bus uintptr, session string) error {
		items, err := secretFind(bus, item)
		if err != nil || len(items) == 0 {
			return err
		}
		reply, err := secretCall(bus, items[0], secretItemIface, "GetSecret", gVariantNewObjectPath(cstr(session)))
		if err != nil {
			return err
		}
		defer gVariantUnref(reply)
		secret := gVariantGetChildValue(reply, 0)
		defer gVariantUnref(secret)
		data := gVariantGetChildValue(secret, 2)
		defer gVariantUnref(data)
		var n uintptr
		p := gVariantGetFixedArray(data, &n, 1)
		if n > 0 && p != 0 {
			value = string(unsafe.Slice((*byte)(cPointer(p)), n))
		}
		ok = true
		return nil
	})
	return value, ok, err
}

// secretValue is a new floating (oayays) of value in session.
func secretValue(session, value string) uintptr {
	parts := []uintptr{gVariantNewObjectPath(cstr(session)), secretBytes(nil), secretBytes([]byte(value)),
		gVariantNewString(cstr("text/plain"))}
	return gVariantNewTuple(&parts[0], uintptr(len(parts)))
}

// secretDefaultCollection is the collection the service's default alias names. An alias naming none, as when the login keyring was never made or was deleted, is driver.ErrNoSecretStore: NSGo leaves making a keyring to the user rather than prompting for one.
func secretDefaultCollection(bus uintptr) (string, error) {
	reply, err := secretCall(bus, secretPath, secretServiceIface, "ReadAlias", gVariantNewString(cstr("default")))
	if err != nil {
		return "", err
	}
	path := secretChildPath(reply, 0)
	gVariantUnref(reply)
	if path == "" || path == "/" {
		return "", fmt.Errorf("secret service: no default collection: %w", driver.ErrNoSecretStore)
	}
	return path, nil
}

func (secretService) WriteSecret(item driver.SecretItem, value string) error {
	return secretRun(func(bus uintptr, session string) error {
		items, err := secretFind(bus, item)
		if err != nil {
			return err
		}
		if len(items) > 0 {
			reply, err := secretCall(bus, items[0], secretItemIface, "SetSecret", secretValue(session, value))
			if err == nil {
				gVariantUnref(reply)
			}
			return err
		}
		collection, err := secretDefaultCollection(bus)
		if err != nil {
			return err
		}
		if err := secretUnlock(bus, []string{collection}); err != nil {
			return err
		}
		str := func(s string) uintptr { return gVariantNewString(cstr(s)) }
		props := []uintptr{
			gVariantNewDictEntry(str("org.freedesktop.Secret.Item.Label"), gVariantNewVariant(str(item.Service))),
			gVariantNewDictEntry(str("org.freedesktop.Secret.Item.Attributes"), gVariantNewVariant(secretAttributes(item, true))),
		}
		t := gVariantTypeNew(cstr("{sv}"))
		array := gVariantNewArray(t, &props[0], uintptr(len(props)))
		gVariantTypeFree(t)
		reply, err := secretCall(bus, collection, secretCollectionIface, "CreateItem", array, secretValue(session, value), gVariantNewBoolean(1))
		if err != nil {
			return err
		}
		prompt := secretChildPath(reply, 1)
		gVariantUnref(reply)
		return secretPrompt(bus, prompt)
	})
}

func (secretService) DeleteSecret(item driver.SecretItem) error {
	return secretRun(func(bus uintptr, _ string) error {
		items, err := secretFind(bus, item)
		if err != nil {
			return err
		}
		for _, path := range items {
			reply, err := secretCall(bus, path, secretItemIface, "Delete")
			if err != nil {
				return err
			}
			prompt := secretChildPath(reply, 0)
			gVariantUnref(reply)
			if err := secretPrompt(bus, prompt); err != nil {
				return err
			}
		}
		return nil
	})
}

func secretProbeCall(bus uintptr, dest, path, iface, method string, args ...uintptr) (uintptr, error) {
	var params uintptr
	if len(args) > 0 {
		params = gVariantNewTuple(&args[0], uintptr(len(args)))
	}
	var gerr uintptr
	reply := gDBusConnectionCallSync(bus, cstr(dest), cstr(path), cstr(iface), cstr(method), params, 0, 0, secretProbeTimeout, 0, &gerr)
	if gerr != 0 {
		defer gErrorFree(gerr)
		return 0, errors.New(goString((*gError)(cPointer(gerr)).message))
	}
	if reply == 0 {
		return 0, errors.New("empty reply")
	}
	return reply, nil
}

func secretChildString(tuple uintptr, i int) string {
	child := gVariantGetChildValue(tuple, uintptr(i))
	defer gVariantUnref(child)
	if goString(gVariantGetTypeString(child)) != "s" {
		return ""
	}
	return goString(gVariantGetString(child, 0))
}

func secretDBusNameOwner(bus uintptr, name string) string {
	reply, err := secretProbeCall(bus, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "GetNameOwner", gVariantNewString(cstr(name)))
	if err != nil {
		return ""
	}
	defer gVariantUnref(reply)
	return secretChildString(reply, 0)
}

func secretOwnerProcess(bus uintptr, owner string) (comm, exe string) {
	reply, err := secretProbeCall(bus, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "GetConnectionUnixProcessID", gVariantNewString(cstr(owner)))
	if err != nil {
		return "", ""
	}
	defer gVariantUnref(reply)
	child := gVariantGetChildValue(reply, 0)
	defer gVariantUnref(child)
	if goString(gVariantGetTypeString(child)) != "u" {
		return "", ""
	}
	pid := gVariantGetUint32(child)
	if pid == 0 {
		return "", ""
	}
	procDir := "/proc/" + strconv.FormatUint(uint64(pid), 10)
	if raw, err := os.ReadFile(procDir + "/comm"); err == nil {
		comm = strings.TrimSpace(string(raw))
	}
	if target, err := os.Readlink(procDir + "/exe"); err == nil {
		exe = target
	}
	return comm, exe
}

func secretOwnerKnownBusNames(bus uintptr, owner string) []string {
	reply, err := secretProbeCall(bus, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "ListNames")
	if err != nil {
		return nil
	}
	defer gVariantUnref(reply)
	names := gVariantGetChildValue(reply, 0)
	defer gVariantUnref(names)
	var matched []string
	for i := range gVariantNChildren(names) {
		entry := gVariantGetChildValue(names, i)
		name := goString(gVariantGetString(entry, 0))
		gVariantUnref(entry)
		if !isCandidateSecretBusName(name) {
			continue
		}
		if secretDBusNameOwner(bus, name) == owner {
			matched = append(matched, name)
		}
	}
	return matched
}

func isCandidateSecretBusName(name string) bool {
	if name == "" || strings.HasPrefix(name, ":") || name == secretName {
		return false
	}
	lower := strings.ToLower(name)
	for _, hint := range []string{"keyring", "kwallet", "keepass", "oo7", "bitwarden", "1password", "secret"} {
		if strings.Contains(lower, hint) {
			return true
		}
	}
	return false
}

func secretCollectionLabel(bus uintptr, path string) string {
	reply, err := secretProbeCall(bus, secretName, path, dbusPropertiesIface, "Get",
		gVariantNewString(cstr(secretCollectionIface)), gVariantNewString(cstr("Label")))
	if err != nil {
		return ""
	}
	defer gVariantUnref(reply)
	boxed := gVariantGetChildValue(reply, 0)
	defer gVariantUnref(boxed)
	v := gVariantGetVariant(boxed)
	defer gVariantUnref(v)
	if goString(gVariantGetTypeString(v)) != "s" {
		return ""
	}
	return goString(gVariantGetString(v, 0))
}

func normalizeSecretProcessName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimSuffix(name, "-wrapped")
	name = strings.TrimPrefix(name, ".")
	return strings.TrimSpace(name)
}

func identifySecretServiceProvider(comm, exe string, busNames []string) string {
	match := func(s string) string {
		lower := strings.ToLower(s)
		switch {
		case strings.Contains(lower, "gnome-keyring") || strings.Contains(lower, "org.gnome.keyring"):
			return "GNOME Keyring"
		case strings.Contains(lower, "kwallet"):
			return "KDE KWallet"
		case strings.Contains(lower, "keepassxc"):
			return "KeePassXC"
		case strings.Contains(lower, "keepass"):
			return "KeePass"
		case strings.Contains(lower, "oo7"):
			return "oo7"
		case strings.Contains(lower, "1password"):
			return "1Password"
		case strings.Contains(lower, "bitwarden"):
			return "Bitwarden"
		case strings.Contains(lower, "pass-secret") || strings.Contains(lower, "pass_secret"):
			return "pass-secret-service"
		default:
			return ""
		}
	}
	for _, name := range busNames {
		if provider := match(name); provider != "" {
			return provider
		}
	}
	exeBase := ""
	if exe != "" {
		exeBase = normalizeSecretProcessName(filepath.Base(exe))
		if provider := match(exeBase); provider != "" {
			return provider
		}
	}
	commName := normalizeSecretProcessName(comm)
	if commName != "" {
		if provider := match(commName); provider != "" {
			return provider
		}
	}
	if exeBase != "" {
		return exeBase
	}
	if commName != "" {
		return commName
	}
	return "Secret Service"
}

// DescribeSecretBackend identifies the active Secret Service provider and
// default collection without unlocking or prompting the user.
func (secretService) DescribeSecretBackend(driver.SecretItem) driver.SecretBackend {
	bindSecrets()
	backend := driver.SecretBackend{
		Kind: driver.SecretBackendFreedesktopSecretService,
		Name: "Secret Service",
	}
	bus := sessionBus()
	if bus == 0 {
		return backend
	}
	var defaultPath string
	if reply, err := secretProbeCall(bus, secretName, secretPath, secretServiceIface, "ReadAlias", gVariantNewString(cstr("default"))); err == nil {
		defaultPath = secretChildPath(reply, 0)
		gVariantUnref(reply)
	}
	owner := secretDBusNameOwner(bus, secretName)
	if owner == "" {
		return backend
	}
	comm, exe := secretOwnerProcess(bus, owner)
	busNames := secretOwnerKnownBusNames(bus, owner)
	backend.Name = identifySecretServiceProvider(comm, exe, busNames)
	if defaultPath != "" && defaultPath != "/" {
		backend.Available = true
		backend.Detail = secretCollectionLabel(bus, defaultPath)
	}
	return backend
}
