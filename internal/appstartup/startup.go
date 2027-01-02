// Package appstartup holds identities shared by native backends and packaging without linking the runtime into the build tool.
package appstartup

import "strings"

// WindowsTaskID is the disabled-by-default MSIX startup task declared by
// the packaging tool and selected by the Windows backend.
const WindowsTaskID = "NSGoStartup"

// StorageAppGroupKey is the Info.plist entry that opts an iOS App Clip and
// its full app into persistent storage in their shared App Group container.
// Widget-only apps keep their existing sandbox storage.
const StorageAppGroupKey = "NSGoStorageAppGroup"

// PushKey is the Info.plist entry of an iOS app that receives push messages (apple.push), as only one signed with the aps-environment entitlement gets a token.
const PushKey = "NSGoPush"

// LocalNetworkProbeType is the Bonjour service type the Apple backends advertise and browse to ask for Local Network access, which nsgo build adds to NSBonjourServices whenever apple.info has NSLocalNetworkUsageDescription, as iOS refuses to browse a type the Info.plist does not list.
const LocalNetworkProbeType = "_nsgo-lnp._tcp"

// AuthenticationNamespace is an app's ID as polkit names actions, in letters, digits, periods and hyphens, with a hyphen for any other character: the name of the policy file nsgo's Linux packages install, and what the action in it begins with.
func AuthenticationNamespace(appID string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return '-'
	}, appID)
}

// AuthenticationAction is the polkit action the Linux backend has the user authenticate for, which nsgo's Linux packages install, "" for an app without an ID.
func AuthenticationAction(appID string) string {
	if appID == "" {
		return ""
	}
	return AuthenticationNamespace(appID) + ".authenticate"
}
