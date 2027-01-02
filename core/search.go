package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// SearchItem is an object indexed with the system's search (IndexItems).
// Opening a search result delivers Link through Scope.OnOpenLinks (and sets
// mobile.OpenedURL on mobile targets).
type SearchItem struct {
	// ID uniquely identifies the item in the app's search index: indexing
	// another item with the same ID replaces it, and RemoveIndexedItems removes
	// it by ID.
	ID string
	// Title is the primary display name shown in search results.
	Title string
	// Subtitle is optional secondary text shown beneath Title in search results.
	Subtitle string
	// Keywords are additional terms that match the item in search queries.
	Keywords []string
	// Link is the app URL delivered to Scope.OnOpenLinks when the user opens
	// the search result.
	Link string
}

// ErrSearchIndexUnavailable is what IndexItems, RemoveIndexedItems and
// RemoveAllIndexedItems report where Env.CanIndexItems is false.
var ErrSearchIndexUnavailable = fmt.Errorf("nsgo: search indexing needs macOS or iOS with Core Spotlight, and a started app: %w", errors.ErrUnsupported)

// ErrSearchItem is what IndexItems and RemoveIndexedItems report for an item
// without an ID, title or valid link, or for an empty ID.
var ErrSearchItem = errors.New("nsgo: a search item needs an ID, a title and a valid link")

// IndexItems adds or replaces items in the system's search index (Core
// Spotlight on macOS and iOS). Opening an indexed item delivers its Link
// through Scope.OnOpenLinks. Call it once the app has started; where
// Env.CanIndexItems is false it returns ErrSearchIndexUnavailable.
func IndexItems(items ...SearchItem) error {
	out := make([]driver.SearchItem, len(items))
	for i, it := range items {
		if strings.TrimSpace(it.ID) == "" || strings.ContainsRune(it.ID, 0) ||
			strings.TrimSpace(it.Title) == "" || strings.ContainsRune(it.Title, 0) ||
			driver.CheckURL(it.Link) != nil {
			return ErrSearchItem
		}
		var keywords []string
		for _, kw := range it.Keywords {
			if kw = strings.TrimSpace(kw); kw != "" {
				keywords = append(keywords, kw)
			}
		}
		out[i] = driver.SearchItem{
			ID:       it.ID,
			Title:    it.Title,
			Subtitle: it.Subtitle,
			Keywords: keywords,
			Link:     it.Link,
		}
	}
	host := driver.CurrentSearchIndexHost()
	if host == nil {
		return ErrSearchIndexUnavailable
	}
	if len(out) == 0 {
		return nil
	}
	return searchIndexError(host.Index(out))
}

// RemoveIndexedItems removes the items named by ids from the system's search
// index. Where Env.CanIndexItems is false it returns ErrSearchIndexUnavailable.
func RemoveIndexedItems(ids ...string) error {
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || strings.ContainsRune(id, 0) {
			return ErrSearchItem
		}
	}
	host := driver.CurrentSearchIndexHost()
	if host == nil {
		return ErrSearchIndexUnavailable
	}
	if len(ids) == 0 {
		return nil
	}
	return searchIndexError(host.Remove(slices.Clone(ids)))
}

// RemoveAllIndexedItems clears every item this app indexed with the system's
// search. Where Env.CanIndexItems is false it returns
// ErrSearchIndexUnavailable.
func RemoveAllIndexedItems() error {
	host := driver.CurrentSearchIndexHost()
	if host == nil {
		return ErrSearchIndexUnavailable
	}
	return searchIndexError(host.RemoveAll())
}

func searchIndexError(err error) error {
	if errors.Is(err, driver.ErrSearchIndexUnavailable) {
		return ErrSearchIndexUnavailable
	}
	return err
}

// CanIndexItems reports whether IndexItems, RemoveIndexedItems and
// RemoveAllIndexedItems index items with the system's search here: on macOS
// and iOS where Core Spotlight is available, or in a test app with
// nsgotest.SearchIndex. Elsewhere (tvOS, Android, Windows, Linux, the web,
// watchOS, HarmonyOS, mini programs and the terminal) it is false. Android's
// AppSearch stores items, but the system promises no search screen that shows
// or opens them.
func (e *Env) CanIndexItems() bool {
	return driver.CurrentSearchIndexHost() != nil
}
