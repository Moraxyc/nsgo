// Package runtime holds the parts of every APK that are not built with the
// app: the manifest nsgo build fills in for each app, and the pins of the Java
// runtime in ../java compiled to dex, and as a jar for the libraries nsgo build
// -embed makes. The nsgo tool downloads those, so packaging needs neither a JDK
// nor the Android SDK, or takes what build.sh wrote here from the same Java.
//
// The Java runtime cannot be built with Go, so prebuilt.txt pins a build that a GitHub prerelease holds, and Git ignores what build.sh writes. Pull requests change only ../java or the runtime's build inputs: CI tests a runtime built from them, and a release publishes and pins a new build in its changelog pull request (go run ./tools/changelog release X.Y.Z, with android-runtime.yml). Between releases a maintainer can do the same in a bot/android-runtime pull request (build.sh says how). Run build.sh to try a change on a device.
package runtime

import _ "embed"

// Prebuilt is the manifest (internal/prebuilt) of the compiled Java runtime: classes.dex, built by d8, and classes.jar, which a host app's build takes. Both hold NSGo's own classes alone.
//
//go:embed prebuilt.txt
var Prebuilt string

// Manifest describes an NSGo app before packaging fills in its package
// name, version and label.
//
//go:embed AndroidManifest.xml
var Manifest []byte
