package ios

import (
	"bytes"
	"encoding/hex"
	"maps"
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// pushInstances are the instances the app registered with Apple's push service, which gives the app one token for them all.
type pushInstances struct {
	mu sync.Mutex
	// load and save keep each instance's endpoint across launches, "" until Apple's service answered.
	load func() map[string]string
	save func(map[string]string)
	// asked are the instances registered since the service last answered.
	asked map[string]bool
}

// add keeps instance, which the service's next answer is for.
func (p *pushInstances) add(instance string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	kept := p.load()
	if _, ok := kept[instance]; !ok {
		kept[instance] = ""
		p.save(kept)
	}
	if p.asked == nil {
		p.asked = map[string]bool{}
	}
	p.asked[instance] = true
}

// remove forgets instance and reports whether it was the last one.
func (p *pushInstances) remove(instance string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.asked, instance)
	kept := p.load()
	if _, ok := kept[instance]; !ok {
		return false
	}
	delete(kept, instance)
	p.save(kept)
	return len(kept) == 0
}

func (p *pushInstances) registrations() []driver.PushRegistration {
	p.mu.Lock()
	defer p.mu.Unlock()
	kept := p.load()
	var regs []driver.PushRegistration
	for _, instance := range slices.Sorted(maps.Keys(kept)) {
		regs = append(regs, driver.PushRegistration{Instance: instance, Distributor: driver.PushDistributorAPNs, Active: kept[instance] != ""})
	}
	return regs
}

// registered keeps endpoint for every instance and returns the events of those that asked for it or had another, as the system also gives a new token unasked.
func (p *pushInstances) registered(endpoint string) []driver.PushEvent {
	p.mu.Lock()
	defer p.mu.Unlock()
	kept := p.load()
	var events []driver.PushEvent
	for _, instance := range slices.Sorted(maps.Keys(kept)) {
		if p.asked[instance] || kept[instance] != endpoint {
			events = append(events, driver.PushEvent{Kind: "registered", Instance: instance, Endpoint: endpoint})
		}
		kept[instance] = endpoint
	}
	p.save(kept)
	p.asked = nil
	return events
}

// failed returns the events of the instances that asked, which keep the endpoint an earlier launch got.
func (p *pushInstances) failed(reason string) []driver.PushEvent {
	p.mu.Lock()
	defer p.mu.Unlock()
	var events []driver.PushEvent
	for _, instance := range slices.Sorted(maps.Keys(p.asked)) {
		events = append(events, driver.PushEvent{Kind: "failed", Instance: instance, Failure: reason})
	}
	p.asked = nil
	return events
}

// apnsEndpoint is where the app's server posts the messages for token, in the sandbox or production environment of Apple's service.
func apnsEndpoint(token []byte, sandbox bool) string {
	host := "api.push.apple.com"
	if sandbox {
		host = "api.sandbox.push.apple.com"
	}
	return "https://" + host + "/3/device/" + hex.EncodeToString(token)
}

// apnsSandbox reports whether the app's tokens are for the sandbox, which the aps-environment of the provisioning profile in its bundle says: the profile's property list is plain text inside its signature. The App Store and TestFlight leave no profile, and their tokens are for production.
func apnsSandbox(profile []byte) bool {
	_, rest, ok := bytes.Cut(profile, []byte("<key>aps-environment</key>"))
	if !ok {
		return false
	}
	_, rest, _ = bytes.Cut(rest, []byte("<string>"))
	environment, _, _ := bytes.Cut(rest, []byte("</string>"))
	return string(environment) == "development"
}
