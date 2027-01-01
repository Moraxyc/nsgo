package nsgotest

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// PushRegistration is a registration mobile.RegisterPush made.
type PushRegistration struct {
	// Distributor is the ID of the distributor it is with.
	Distributor string
	Description string
	// Active reports whether a PushRegistered event arrived for this registration.
	Active bool
}

type pushModel struct {
	distributors []core.PushDistributor

	mu            sync.Mutex
	registrations map[string]PushRegistration
}

// Push has the app receive push messages in the model, through distributors: mobile.PushSupported reports true, PushDistributors lists them, RegisterPush and UnregisterPush change PushRegistrations, and DeliverPush runs the handler mobile.OnPush set. The service is process-wide, so tests using it must run one at a time.
func Push(distributors ...core.PushDistributor) Option {
	return func(a *App) {
		a.push = &pushModel{distributors: distributors, registrations: map[string]PushRegistration{}}
	}
}

func (p *pushModel) connect(a *App) {
	a.t.Helper()
	disconnect, ok := driver.ConnectPushTest(&driver.PushHost{
		Run: a.backgroundRunHost(),
		Distributors: func() ([]driver.PushDistributor, error) {
			found := make([]driver.PushDistributor, len(p.distributors))
			for i, d := range p.distributors {
				found[i] = driver.PushDistributor(d)
			}
			return found, nil
		},
		Registrations: func() ([]driver.PushRegistration, error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			keys := slices.Sorted(maps.Keys(p.registrations))
			out := make([]driver.PushRegistration, 0, len(keys))
			for _, k := range keys {
				r := p.registrations[k]
				out = append(out, driver.PushRegistration{
					Instance:    k,
					Distributor: r.Distributor,
					Active:      r.Active,
				})
			}
			return out, nil
		},
		Register: func(distributor, instance, description string) error {
			p.mu.Lock()
			defer p.mu.Unlock()
			prev, ok := p.registrations[instance]
			active := ok && prev.Distributor == distributor && prev.Active
			p.registrations[instance] = PushRegistration{Distributor: distributor, Description: description, Active: active}
			return nil
		},
		Unregister: func(instance string) error {
			p.mu.Lock()
			defer p.mu.Unlock()
			delete(p.registrations, instance)
			return nil
		},
	})
	if !ok {
		a.t.Fatal("nsgotest: another app owns push; run push tests one at a time")
		return
	}
	a.t.Cleanup(disconnect)
}

// PushRegistrations are the app's push registrations by instance. It needs the Push option.
func (a *App) PushRegistrations() map[string]PushRegistration {
	a.t.Helper()
	if a.push == nil {
		a.t.Fatal("nsgotest: PushRegistrations needs the Push option")
		return nil
	}
	a.push.mu.Lock()
	defer a.push.mu.Unlock()
	return maps.Clone(a.push.registrations)
}

// DeliverPush runs the handler mobile.OnPush set for events, on the test's goroutine, as when a distributor sends them. It settles once the handler returns, and returns the handler's error, or mobile.ErrNoPushHandler without one. It needs the Push option.
func (a *App) DeliverPush(ctx context.Context, events ...core.PushEvent) error {
	a.t.Helper()
	if a.push == nil {
		a.t.Fatal("nsgotest: DeliverPush needs the Push option")
		return nil
	}
	a.push.mu.Lock()
	for _, e := range events {
		switch e.Kind {
		case core.PushRegistered:
			if r, ok := a.push.registrations[e.Instance]; ok {
				r.Active = true
				a.push.registrations[e.Instance] = r
			}
		case core.PushUnregistered:
			delete(a.push.registrations, e.Instance)
		case core.PushFailed:
			if r, ok := a.push.registrations[e.Instance]; ok && !r.Active {
				delete(a.push.registrations, e.Instance)
			}
		}
	}
	a.push.mu.Unlock()
	sent := make([]driver.PushEvent, len(events))
	for i, e := range events {
		sent[i] = driver.PushEvent{Kind: string(e.Kind), Instance: e.Instance, Endpoint: e.Endpoint, Message: e.Message, Failure: string(e.Failure)}
	}
	err := driver.RunPush(ctx, sent)
	if err == driver.ErrNoPushHandler {
		err = core.ErrNoPushHandler
	}
	a.Settle()
	return err
}
