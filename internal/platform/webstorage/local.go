//go:build js && wasm

// Package webstorage implements key-value persistence over the browser's Web
// Storage APIs, shared by the web backend and the HarmonyOS fallback for older
// hosts without a sandbox file bridge.
package webstorage

import (
	"fmt"
	"strings"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// Local keeps an app's entries in globalThis.localStorage, each under its key
// prefixed with "nsgo:<app id>:", so apps sharing an origin stay isolated.
type Local struct {
	prefix string
}

// AppID normalizes an empty app identifier to "default".
func AppID(id string) string {
	if id == "" {
		return "default"
	}
	return id
}

// NewLocal returns a Local storage backend scoped to app id.
func NewLocal(id string) *Local {
	return &Local{prefix: "nsgo:" + AppID(id) + ":"}
}

// Global reads a property from globalThis through Reflect.get so exceptions
// thrown by restricted contexts (such as opaque-origin frames reading
// localStorage or indexedDB) panic as a catchable js.Error instead of aborting.
func Global(name string) js.Value {
	return js.Global().Get("Reflect").Call("get", js.Global(), name)
}

// Catch recovers a js.Error panic during op and stores it in *err.
func Catch(op string, err *error) {
	if r := recover(); r != nil {
		if e, ok := r.(js.Error); ok {
			*err = fmt.Errorf("%s: %s", op, e.Value.Call("toString").String())
			return
		}
		panic(r)
	}
}

func localStorageValue() (js.Value, error) {
	ls := Global("localStorage")
	if !ls.Truthy() {
		return ls, fmt.Errorf("localStorage is unavailable")
	}
	return ls, nil
}

// Load reads every entry belonging to this app from localStorage.
func (l *Local) Load() (entries map[string]string, err error) {
	defer Catch("localStorage load", &err)
	ls, err := localStorageValue()
	if err != nil {
		return nil, err
	}
	entries = map[string]string{}
	for _, k := range l.keys(ls) {
		if v := ls.Call("getItem", k); !v.IsNull() {
			entries[k[len(l.prefix):]] = v.String()
		}
	}
	return entries, nil
}

// Read returns the value localStorage now keeps for key.
func (l *Local) Read(key string) (value string, ok bool, err error) {
	defer Catch("localStorage read", &err)
	ls, err := localStorageValue()
	if err != nil {
		return "", false, err
	}
	v := ls.Call("getItem", l.prefix+key)
	if v.IsNull() {
		return "", false, nil
	}
	return v.String(), true, nil
}

// Changed says what a storage event changed of this app's entries: key, all
// of them when the storage was cleared, or, with ok false, none, as for
// another app's key or sessionStorage, which fires the event too.
func (l *Local) Changed(e js.Value) (key string, all, ok bool) {
	var err error
	defer Catch("storage event", &err)
	ls, err := localStorageValue()
	if err != nil || !e.Get("storageArea").Equal(ls) {
		return "", false, false
	}
	k := e.Get("key")
	if k.IsNull() {
		return "", true, true
	}
	key, ok = strings.CutPrefix(k.String(), l.prefix)
	return key, false, ok
}

// keys returns the stored keys with the app's prefix.
func (l *Local) keys(ls js.Value) []string {
	var keys []string
	for i, n := 0, ls.Get("length").Int(); i < n; i++ {
		k := ls.Call("key", i).String()
		if strings.HasPrefix(k, l.prefix) {
			keys = append(keys, k)
		}
	}
	return keys
}

// Write applies c to localStorage, logging any error.
func (l *Local) Write(c driver.StorageChange) {
	if err := l.WriteErr(c); err != nil {
		logging.Errorf("nsgo: the app's storage could not be written: %v", err)
	}
}

// WriteErr applies c to localStorage and returns any error reported by the host.
func (l *Local) WriteErr(c driver.StorageChange) (err error) {
	defer Catch("localStorage write", &err)
	ls, err := localStorageValue()
	if err != nil {
		return err
	}
	switch c.Op {
	case driver.StorageSet:
		ls.Call("setItem", l.prefix+c.Key, c.Value)
	case driver.StorageRemove:
		ls.Call("removeItem", l.prefix+c.Key)
	case driver.StorageClear:
		for _, k := range l.keys(ls) {
			ls.Call("removeItem", k)
		}
	}
	return nil
}
