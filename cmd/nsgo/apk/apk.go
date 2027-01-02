// Package apk writes Android packages: the ZIP archive, the binary
// manifest and the v2 signature. Every NSGo build needs only Go, so the
// Android SDK's aapt2, d8 and apksigner stay out of it; the Java runtime
// comes prebuilt from platform/android/runtime.
package apk

import (
	"errors"
	"io"
)

// Write writes an APK to w: template's manifest with m filled in,
// then files, and the resource table the system expects, which holds the
// launcher icon, app names, network policy and launch screen when m has them.
// It signs the APK with key, or leaves it unsigned when key is nil.
func Write(w io.Writer, template []byte, m Manifest, files []File, key *Key) error {
	manifest, err := EncodeManifest(template, m)
	if err != nil {
		return err
	}
	all := []File{{Name: "AndroidManifest.xml", Data: manifest, Stored: true}}
	all = append(all, files...)
	if m.Icon != nil {
		all = append(all, File{Name: iconFile, Data: m.Icon, Stored: true})
	}
	if m.Adaptive != nil {
		adaptive, err := adaptiveFiles(m.Adaptive)
		if err != nil {
			return err
		}
		all = append(all, adaptive...)
	}
	all = append(all, launchFiles(m)...)
	xmlFiles := m.xmlResources()
	for i, resource := range append(xmlFiles, m.layoutResources()...) {
		data, err := encodeXML(resource.node(), m.Icon != nil)
		if err != nil {
			return err
		}
		// Layouts are compressed: a widget's timers have one for each font.
		all = append(all, File{Name: resource.file, Data: data, Stored: i < len(xmlFiles)})
	}
	all = append(all, File{Name: "resources.arsc", Data: resources(m), Stored: true})
	zip, err := archive(all)
	if err != nil {
		return err
	}
	if key == nil {
		if m.InstallChannel != "" {
			return errors.New("an unsigned APK has no signing block to hold its install channel")
		}
		_, err = w.Write(zip)
		return err
	}
	signed, err := signWithChannel(zip, key, m.InstallChannel)
	if err != nil {
		return err
	}
	_, err = w.Write(signed)
	return err
}
