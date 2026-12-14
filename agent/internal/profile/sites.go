// Sites: one agent often serves several applications (every project of a developer's machine, the virtual hosts of
// a server), whose "GET /" have nothing to do with each other. The probe names the site of each request.

package profile

import (
	"slices"
	"strings"
)

// siteOf is the site of a request; empty for a command line and for probes older than 1.9.4.
func siteOf(facts map[string]string) string {
	site := strings.ToLower(strings.TrimSpace(facts["site"]))
	// The same site with and without the port its scheme implies.
	return strings.TrimSuffix(strings.TrimSuffix(site, ":80"), ":443")
}

// Sites lists the sites of the requests kept, in alphabetical order.
func (s *Store) Sites() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	sites := []string{}
	for _, r := range s.requests {
		if r.Site != "" && !seen[r.Site] {
			seen[r.Site] = true
			sites = append(sites, r.Site)
		}
	}
	slices.Sort(sites)
	return sites
}

// siteEndpoint is an endpoint of a site: what requests are compared by.
type siteEndpoint struct{ site, endpoint string }

// historyKey names the endpoint in the history, whose file keys endpoints by a string. Without a site it is the
// endpoint itself, as before sites were known.
func (e siteEndpoint) historyKey() string {
	if e.site == "" {
		return e.endpoint
	}
	return e.endpoint + "\t" + e.site
}

func siteEndpointOf(historyKey string) siteEndpoint {
	endpoint, site, _ := strings.Cut(historyKey, "\t")
	return siteEndpoint{site: site, endpoint: endpoint}
}
