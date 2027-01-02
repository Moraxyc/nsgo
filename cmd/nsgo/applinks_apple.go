package main

import (
	"fmt"
	"slices"
	"strings"
)

const associatedDomainsEntitlement = "com.apple.developer.associated-domains"

// appLinkDomains are full-app universal link entitlements. App Clips keep their separate appclips: domains and never inherit these claims.
func (p *project) appLinkDomains() []any {
	if p.clipParent != "" {
		return nil
	}
	var domains []any
	for _, domain := range p.associatedDomains() {
		domains = append(domains, domain)
	}
	return domains
}

// associatedDomains are app_links' hosts as Apple's entitlement names them, each once: it has no paths, which the host's association file chooses.
func (p *project) associatedDomains() []string {
	var domains []string
	for _, link := range p.AppLinks {
		host, _, _ := strings.Cut(link, "/")
		if domain := "applinks:" + host; !slices.Contains(domains, domain) {
			domains = append(domains, domain)
		}
	}
	return domains
}

// claimAppLinks restricts profile-provided Associated Domains to the full app's explicit declarations. Xcode-managed builds claim these same values when requesting the automatically provisioned profile.
func (p *project) claimAppLinks(entitlements, granted map[string]any) error {
	domains := p.appLinkDomains()
	if len(domains) == 0 {
		return nil
	}
	// App Store profiles grant every domain as the string "*".
	all := granted[associatedDomainsEntitlement] == any("*")
	allowed, _ := granted[associatedDomainsEntitlement].([]any)
	for _, domain := range domains {
		if !all && !slices.Contains(allowed, any("*")) && !slices.Contains(allowed, domain) {
			return fmt.Errorf("the provisioning profile does not grant Associated Domains for %s; enable the capability for %s and renew the profile", domain, p.ID)
		}
	}
	entitlements[associatedDomainsEntitlement] = domains
	return nil
}
