package android

import (
	"errors"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// filterCaptures keeps ItemCapture away from a runtime that does not set capCapture, answering each capture unavailable instead: mount items carry no length, so a runtime built before SurfaceCapture.java would misread the rest of the batch. It copies b rather than change it, since a test's observer may hold the batch.
func filterCaptures(capable bool, b *driver.MountBatch, dispatch func(driver.Event)) *driver.MountBatch {
	capture := func(it driver.MountItem) bool { return it.Kind == driver.ItemCapture }
	if capable || !slices.ContainsFunc(b.Items, capture) {
		return b
	}
	for _, it := range b.Items {
		if capture(it) {
			dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoCapture})
		}
	}
	out := *b
	out.Items = slices.DeleteFunc(slices.Clone(b.Items), capture)
	return &out
}

// filterWebSubresources keeps a web view's subresource policy from a runtime that does not set capWebSubresources, which would misread the rest of the batch: such a view gets its config without the policy and with an empty source, so it loads nothing it might not, and an EventError says why. It copies b and the configs it changes rather than change them, since a test's observer may hold the batch.
func filterWebSubresources(capable bool, b *driver.MountBatch, dispatch func(driver.Event)) *driver.MountBatch {
	restricted := func(it driver.MountItem) bool {
		return it.Kind == driver.ItemWeb && it.Web() != nil && it.Web().Subresources != nil
	}
	if capable || !slices.ContainsFunc(b.Items, restricted) {
		return b
	}
	out := *b
	out.Items = slices.Clone(b.Items)
	for i, it := range out.Items {
		if !restricted(it) {
			continue
		}
		c := *it.Web()
		refusedURL := c.Source.Src
		c.Subresources, c.Source = nil, driver.WebSource{Src: "about:blank"}
		out.Items[i].Payload = &c
		dispatch(driver.Event{
			Kind:       driver.EventError,
			ID:         it.ID,
			Text:       noWebSubresources,
			Data:       &driver.WebFailure{Err: errors.ErrUnsupported},
			Navigation: &driver.WebNavigation{URL: refusedURL},
		})
	}
	return &out
}

// noWebSubresources is the error of a web view whose subresource policy the Android runtime cannot hold.
const noWebSubresources = "nsgo: this Android runtime cannot restrict a web view's subresources, so the view loads nothing"

// filterWebDataStore refuses a web view with a non-empty named DataStore (without Incognito) on Android (which omits AndroidX WebKit's ProfileStore), loading about:blank and reporting an EventError wrapping errors.ErrUnsupported so named profiles never silently share the app's default store.
func filterWebDataStore(b *driver.MountBatch, dispatch func(driver.Event)) *driver.MountBatch {
	named := func(it driver.MountItem) bool {
		return it.Kind == driver.ItemWeb && it.Web() != nil && !it.Web().Incognito && it.Web().DataStore != ""
	}
	if !slices.ContainsFunc(b.Items, named) {
		return b
	}
	out := *b
	out.Items = slices.Clone(b.Items)
	for i, it := range out.Items {
		if !named(it) {
			continue
		}
		c := *it.Web()
		refusedURL := c.Source.Src
		if refusedURL == "" {
			refusedURL = c.Source.BaseURL
		}
		c.DataStore, c.Source = "", driver.WebSource{Src: "about:blank"}
		out.Items[i].Payload = &c
		dispatch(driver.Event{
			Kind:       driver.EventError,
			ID:         it.ID,
			Text:       driver.NoWebDataStore,
			Data:       &driver.WebFailure{Err: errors.ErrUnsupported},
			Navigation: &driver.WebNavigation{URL: refusedURL},
		})
	}
	return &out
}

// filterWebProxy refuses a web view with a Proxy on Android (where per-view proxies are unsupported), loading about:blank and reporting an EventError wrapping errors.ErrUnsupported so traffic never silently bypasses the requested proxy.
func filterWebProxy(b *driver.MountBatch, dispatch func(driver.Event)) *driver.MountBatch {
	proxied := func(it driver.MountItem) bool {
		return it.Kind == driver.ItemWeb && it.Web() != nil && it.Web().Proxy.URL != ""
	}
	if !slices.ContainsFunc(b.Items, proxied) {
		return b
	}
	out := *b
	out.Items = slices.Clone(b.Items)
	for i, it := range out.Items {
		if !proxied(it) {
			continue
		}
		c := *it.Web()
		refusedURL := c.Source.Src
		c.Proxy, c.Source = driver.WebProxy{}, driver.WebSource{Src: "about:blank"}
		out.Items[i].Payload = &c
		dispatch(driver.Event{
			Kind:       driver.EventError,
			ID:         it.ID,
			Text:       noWebProxy,
			Data:       &driver.WebFailure{Err: errors.ErrUnsupported},
			Navigation: &driver.WebNavigation{URL: refusedURL},
		})
	}
	return &out
}

const noWebProxy = "nsgo: Android does not support per-view web view proxies, so the view loads nothing"

// filterWebSnapshots answers each WebSnapshot web command unavailable and drops it when the runtime does not set capWebSnapshot, as one built before WebNode.snapshot would never answer it. Those that ask for a PDF go the same way on every runtime: an app cannot create PrintDocumentAdapter's callbacks, so only the system's print dialog can print a WebView. It does the same with every WebFindText command, which no runtime reads. It copies b rather than change it, since a test's observer may hold the batch.
func filterWebSnapshots(capable bool, b *driver.MountBatch, dispatch func(driver.Event)) *driver.MountBatch {
	refused := func(it driver.MountItem) bool {
		if it.Kind != driver.ItemWebCommand {
			return false
		}
		if it.WebCommand == driver.WebFindText {
			return true
		}
		if it.WebCommand != driver.WebSnapshotPage {
			return false
		}
		opts, _ := it.Data().(*driver.WebSnapshot)
		return !capable || opts != nil && opts.PDF
	}
	if !slices.ContainsFunc(b.Items, refused) {
		return b
	}
	for _, it := range b.Items {
		if refused(it) {
			if ev, ok := driver.NoWebAnswer(&it); ok {
				dispatch(ev)
			}
		}
	}
	out := *b
	out.Items = slices.DeleteFunc(slices.Clone(b.Items), refused)
	return &out
}
