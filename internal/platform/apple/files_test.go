//go:build darwin

package apple

import (
	"slices"
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// identifiers returns the identifiers of an array of UTTypes.
func identifiers(types objc.ID) []string {
	var ids []string
	ForEach(types, func(t objc.ID) { ids = append(ids, GoString(t.Send(sel("identifier")))) })
	return ids
}

func TestContentTypesNameTheSystemsTypes(t *testing.T) {
	for _, c := range []struct {
		types []string
		want  []string
	}{
		{[]string{".zip", "application/pdf", "image/*"}, []string{"public.zip-archive", "com.adobe.pdf", "public.image"}},
		{[]string{"application/x-nsgo-unknown"}, []string{"public.data"}},
		{[]string{"application/*"}, []string{"public.data"}},
		{nil, []string{"public.data"}},
	} {
		if got := identifiers(ContentTypes(driver.FilesRequest{Types: c.types}, false)); !slices.Equal(got, c.want) {
			t.Errorf("%v offers %v, want %v", c.types, got, c.want)
		}
	}
	// APKs, whose identifier differs between releases, are not every file.
	if got := identifiers(ContentTypes(driver.FilesRequest{Types: []string{"application/vnd.android.package-archive"}}, false)); len(got) != 1 || got[0] == "public.data" {
		t.Errorf("APKs offer %v", got)
	}
	if got := GoString(SaveType("Notes.txt").Send(sel("identifier"))); got != "public.plain-text" {
		t.Errorf("a text file saves as %s", got)
	}
	if SaveType("Makefile") != 0 {
		t.Error("a name without an extension has a type")
	}
	if got := identifiers(SaveTypes(driver.SaveRequest{Name: "photo.jpg", Types: []string{".jpg", "image/png", "image/*"}})); !slices.Equal(got, []string{"public.jpeg", "public.png"}) {
		t.Errorf("SaveTypes(photo.jpg, jpg/png) = %v", got)
	}
	if got := identifiers(SaveTypes(driver.SaveRequest{Name: "Untitled", Types: []string{"application/pdf"}})); !slices.Equal(got, []string{"com.adobe.pdf"}) {
		t.Errorf("SaveTypes(Untitled, pdf) = %v", got)
	}
	if got := identifiers(SaveTypes(driver.SaveRequest{Name: "theme.crychic_theme.yaml", Types: []string{".crychic_theme.yaml", ".yaml"}})); len(got) != 1 {
		t.Errorf("SaveTypes(compound yaml) = %v", got)
	}
	if SaveTypes(driver.SaveRequest{Name: "Makefile", Types: []string{"image/*"}}) != 0 {
		t.Error("SaveTypes returned types for extensionless name and wildcard family")
	}
}

// TestContentTypesOfferPackages keeps apps, which are folders, from being greyed out in an open panel that asks for them.
func TestContentTypesOfferPackages(t *testing.T) {
	apps := driver.FilesRequest{Types: []string{".app"}}
	if got := identifiers(ContentTypes(apps, true)); !slices.Contains(got, "com.apple.application-bundle") {
		t.Errorf(".app offers %v, without app bundles", got)
	}
	if got := identifiers(ContentTypes(apps, false)); slices.Contains(got, "com.apple.application-bundle") {
		t.Errorf(".app offers %v where packages cannot be picked", got)
	}
	// An extension that only files have offers nothing more.
	if got := identifiers(ContentTypes(driver.FilesRequest{Types: []string{".zip"}}, true)); !slices.Equal(got, []string{"public.zip-archive"}) {
		t.Errorf(".zip offers %v", got)
	}
}
