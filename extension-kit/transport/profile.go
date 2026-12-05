// Package transport describes host-executed requests. A profile is data, not a
// network grant: the installer must check every origin against its own consent.
package transport

import (
	"errors"
	"mosaune/extensionkit/configuration"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"
)

type Source struct {
	ID           string         `json:"id"`
	BaseURL      string         `json:"baseURL"`
	Format       string         `json:"format"`
	MaxBytes     int64          `json:"maxBytes"`
	TimeoutMS    int            `json:"timeoutMs"`
	IntervalMS   int            `json:"intervalMs"`
	CacheSeconds int            `json:"cacheSeconds"`
	CachePaths   map[string]int `json:"cachePaths,omitempty"`
	Credential   string         `json:"credential,omitempty"`
	Auth         string         `json:"auth,omitempty"`
	QueryKey     string         `json:"queryKey,omitempty"`
	// Redirects lists the other origins ("https://host") a response of this
	// source may redirect to. The first request always targets BaseURL; every
	// hop is checked against BaseURL and this list. A source with a credential
	// declares none: a secret is never sent towards another origin. Like
	// BaseURL, these origins are destinations the network consent must cover.
	Redirects []string `json:"redirects,omitempty"`
	// RedirectDomains lists DNS names ("archive.org") whose subdomains
	// ("ia800100.us.archive.org"), and never the name itself, a redirect of
	// this source may reach, over https on the default port. Each name must be
	// an origin this source already declares exactly (BaseURL or Redirects):
	// the scope widens a named destination, never introduces one. Matching is
	// on label boundaries; consent shows the scope as "*.name".
	RedirectDomains []string `json:"redirectDomains,omitempty"`
}

// MaxRedirects bounds the declared redirect origins, and separately the
// redirect domains, of one source.
const MaxRedirects = 4

var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// validRedirectDomain accepts a normalized DNS name of at least two labels
// whose last label is not numeric (no IP address), declared exactly as an
// origin of the same source, and which is not itself a public suffix, ICANN
// ("co.uk", "com.au") or private ("github.io"): its subdomains would belong
// to unrelated owners. The list is the maintained Public Suffix List compiled
// into golang.org/x/net/publicsuffix, available offline.
func validRedirectDomain(domain string, origins map[string]bool) bool {
	labels := strings.Split(domain, ".")
	if len(domain) > 253 || len(labels) < 2 || !origins["https://"+domain] {
		return false
	}
	for _, l := range labels {
		if !dnsLabel.MatchString(l) {
			return false
		}
	}
	if strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return false
	}
	suffix, _ := publicsuffix.PublicSuffix(domain)
	return suffix != domain
}

// RedirectAllowed reports whether a redirect hop may reach u: the source's
// own origin, a declared origin, or a strict subdomain of a declared domain.
func (s Source) RedirectAllowed(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" {
		return false
	}
	origin := u.Scheme + "://" + u.Host
	if origin == s.Origin() || slices.Contains(s.Redirects, origin) {
		return true
	}
	host := strings.ToLower(u.Hostname())
	for _, d := range s.RedirectDomains {
		if strings.HasSuffix(host, "."+d) && len(host) > len(d)+1 {
			return true
		}
	}
	return false
}

// Origin returns "scheme://host" of the source's BaseURL.
func (s Source) Origin() string {
	u, e := url.Parse(s.BaseURL)
	if e != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// Hosts lists every network destination the profile declares: base hosts,
// then redirect hosts, then redirect domains as "*.name", without duplicates.
func (p Profile) Hosts() []string {
	hosts, seen := []string{}, map[string]bool{}
	add := func(raw string) {
		if u, e := url.Parse(raw); e == nil && u.Host != "" && !seen[u.Host] {
			seen[u.Host] = true
			hosts = append(hosts, u.Host)
		}
	}
	for _, s := range p.Sources {
		add(s.BaseURL)
	}
	for _, s := range p.Sources {
		for _, r := range s.Redirects {
			add(r)
		}
	}
	for _, s := range p.Sources {
		for _, d := range s.RedirectDomains {
			if !seen["*."+d] {
				seen["*."+d] = true
				hosts = append(hosts, "*."+d)
			}
		}
	}
	return hosts
}

// validRedirect accepts a bare https origin: no user, port, path, query or
// fragment, distinct from the source's own origin.
func validRedirect(raw, own string) bool {
	u, e := url.Parse(raw)
	return e == nil && len(raw) <= 255 && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Port() == "" && u.Path == "" && u.RawPath == "" && !u.ForceQuery && u.RawQuery == "" && u.Fragment == "" && !strings.Contains(raw, "#") && raw == u.Scheme+"://"+u.Host && raw != own && strings.ToLower(raw) == raw
}

type Profile struct {
	Version         int      `json:"version"`
	Language        string   `json:"language"`
	Region          string   `json:"region"`
	LanguageSetting string   `json:"languageSetting,omitempty"`
	RegionSetting   string   `json:"regionSetting,omitempty"`
	Sources         []Source `json:"sources"`
}

var name = regexp.MustCompile(`^[a-z][a-zA-Z0-9_-]{0,47}$`)
var language = regexp.MustCompile(`^[a-z]{2}(?:-[A-Z]{2})?$`)
var region = regexp.MustCompile(`^[A-Z]{2}$`)

func (p Profile) Validate(settings configuration.Schema) error {
	bad := errors.New("invalid provider transport profile")
	if p.Version != 1 || !language.MatchString(p.Language) || !region.MatchString(p.Region) || len(p.Sources) < 1 || len(p.Sources) > 12 {
		return bad
	}
	fields := map[string]configuration.Field{}
	for _, f := range settings.Fields {
		fields[f.ID] = f
	}
	for _, binding := range []struct {
		id      string
		pattern *regexp.Regexp
	}{{p.LanguageSetting, language}, {p.RegionSetting, region}} {
		if binding.id == "" {
			continue
		}
		f, ok := fields[binding.id]
		if !ok || f.Type != "select" {
			return bad
		}
		for _, o := range f.Options {
			if !binding.pattern.MatchString(o.Value) {
				return bad
			}
		}
	}
	seen := map[string]bool{}
	for _, s := range p.Sources {
		u, e := url.Parse(s.BaseURL)
		if !name.MatchString(s.ID) || seen[s.ID] || e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" || len(s.BaseURL) > 512 || strings.HasSuffix(s.BaseURL, "/") || !safePath(u.Path) || s.TimeoutMS < 100 || s.TimeoutMS > 20000 || s.IntervalMS < 0 || s.IntervalMS > 5000 || s.CacheSeconds < 0 || s.CacheSeconds > 604800 || len(s.CachePaths) > 32 {
			return bad
		}
		seen[s.ID] = true
		if len(s.Redirects) > MaxRedirects || len(s.Redirects) > 0 && s.Auth != "" {
			return bad
		}
		redirects := map[string]bool{}
		for _, r := range s.Redirects {
			if redirects[r] || !validRedirect(r, s.Origin()) {
				return bad
			}
			redirects[r] = true
		}
		if len(s.RedirectDomains) > MaxRedirects || len(s.RedirectDomains) > 0 && s.Auth != "" {
			return bad
		}
		origins := map[string]bool{s.Origin(): true}
		for r := range redirects {
			origins[r] = true
		}
		domains := map[string]bool{}
		for _, d := range s.RedirectDomains {
			if domains[d] || !validRedirectDomain(d, origins) {
				return bad
			}
			domains[d] = true
		}
		limit := int64(2 << 20)
		if s.Format == "image" {
			limit = 8 << 20
		} else if s.Format != "json" {
			return bad
		}
		if s.MaxBytes < 1 || s.MaxBytes > limit {
			return bad
		}
		for path, ttl := range s.CachePaths {
			if path == "" || !strings.HasPrefix(path, "/") || !safePath(path) || ttl < 0 || ttl > 604800 {
				return bad
			}
		}
		if s.Auth == "" {
			if s.Credential != "" || s.QueryKey != "" {
				return bad
			}
		} else {
			f, ok := fields[s.Credential]
			if !ok || f.Type != "secret" || s.Format != "json" {
				return bad
			}
			if s.Auth != "bearer" && s.Auth != "query" && s.Auth != "key-or-bearer" {
				return bad
			}
			if s.Auth == "bearer" {
				if s.QueryKey != "" {
					return bad
				}
			} else if !name.MatchString(s.QueryKey) {
				return bad
			}
		}
	}
	return nil
}
func safePath(path string) bool {
	if strings.ContainsAny(path, "\\%?#\x00\r\n") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == ".." || part == "." {
			return false
		}
	}
	return true
}
func (p Profile) Source(id string) (Source, error) {
	for _, s := range p.Sources {
		if s.ID == id {
			return s, nil
		}
	}
	return Source{}, errors.New("undeclared provider source")
}
func (s Source) URL(path string) (string, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || !safePath(path) {
		return "", errors.New("invalid provider path")
	}
	return s.BaseURL + path, nil
}
func (s Source) TTL(path string) int {
	if v, ok := s.CachePaths[path]; ok {
		return v
	}
	return s.CacheSeconds
}
