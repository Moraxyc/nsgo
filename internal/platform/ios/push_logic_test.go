package ios

import (
	"maps"
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func testPushInstances(stored map[string]string) *pushInstances {
	return &pushInstances{
		load: func() map[string]string { return maps.Clone(stored) },
		save: func(kept map[string]string) {
			clear(stored)
			maps.Copy(stored, kept)
		},
	}
}

func TestPushInstances(t *testing.T) {
	stored := map[string]string{}
	p := testPushInstances(stored)
	p.add("bob")
	p.add("alice")
	registered := func(instance, endpoint string) driver.PushEvent {
		return driver.PushEvent{Kind: "registered", Instance: instance, Endpoint: endpoint}
	}
	expect := func(what string, got, want []driver.PushEvent) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: events %+v, want %+v", what, got, want)
		}
	}
	if regs := p.registrations(); len(regs) != 2 || regs[0] != (driver.PushRegistration{Instance: "alice", Distributor: driver.PushDistributorAPNs}) {
		t.Errorf("registrations before the answer: %+v", regs)
	}
	expect("first token", p.registered("one"), []driver.PushEvent{registered("alice", "one"), registered("bob", "one")})
	expect("the same token unasked", p.registered("one"), nil)
	expect("a new token unasked", p.registered("two"), []driver.PushEvent{registered("alice", "two"), registered("bob", "two")})

	// The next launch asks again and hears the token it has.
	p = testPushInstances(stored)
	p.add("alice")
	expect("next launch", p.registered("two"), []driver.PushEvent{registered("alice", "two")})

	p.add("bob")
	expect("failure", p.failed("NETWORK"), []driver.PushEvent{{Kind: "failed", Instance: "bob", Failure: "NETWORK"}})
	if regs := p.registrations(); len(regs) != 2 || !regs[1].Active {
		t.Errorf("registrations after a failure: %+v", regs)
	}

	p.add("bob")
	if p.remove("bob") {
		t.Error("bob was the last instance beside alice")
	}
	expect("removed before the answer", p.registered("two"), nil)
	if p.remove("carol") {
		t.Error("an instance that is not registered was the last")
	}
	if !p.remove("alice") || len(stored) != 0 {
		t.Errorf("alice was not the last instance: %v", stored)
	}
}

func TestAPNsEndpoint(t *testing.T) {
	profile := func(environment string) []byte {
		return []byte("0\x82\x01<?xml version=\"1.0\"?><plist><dict><key>Entitlements</key><dict>\n\t<key>aps-environment</key>\n\t<string>" + environment + "</string>\n</dict></dict></plist>\x00\xa0")
	}
	token := []byte{0x00, 0xab, 0x12}
	for _, tc := range []struct {
		name    string
		profile []byte
		want    string
	}{
		{"development", profile("development"), "https://api.sandbox.push.apple.com/3/device/00ab12"},
		{"ad hoc", profile("production"), "https://api.push.apple.com/3/device/00ab12"},
		{"App Store", nil, "https://api.push.apple.com/3/device/00ab12"},
		{"cut short", []byte("<key>aps-environment</key>"), "https://api.push.apple.com/3/device/00ab12"},
	} {
		if got := apnsEndpoint(token, apnsSandbox(tc.profile)); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}
