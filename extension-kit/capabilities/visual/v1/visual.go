// Package visual is the common multi-step image workflow (metadata.visual.v1),
// offered to every provider package that declares it and passes the same
// signature, declaration and consent checks (E3 lot 2c). The module decides
// each step from the previous reply; the host executes the request on a
// source the package declared, within fixed bounds, and never hands image
// bytes or credentials to the module.
package visual

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	Capability = "metadata.visual.v1"
	Operation  = "step"
	// Prefix marks an image reference resolved by the workflow.
	Prefix = "visual:"
	// Bounds of one workflow, fixed by the host for every provider.
	MaxSteps      = 6
	MaxState      = 8 << 10
	MaxBody       = 512 << 10
	MaxTotalBytes = 1 << 20
	MaxQuery      = 16
)

// Ref is the grammar of a workflow reference, prefix included.
var Ref = regexp.MustCompile(`^visual:[A-Za-z0-9][A-Za-z0-9_.:/-]{0,199}$`)

var queryKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,39}$`)

// Query is sent to the module at each step. State is the opaque state the
// module returned at the previous step; Status and Body are the result of
// the previous JSON request (Status 404 with an empty body for a missing
// resource). The first call has none of them.
type Query struct {
	Ref    string          `json:"ref"`
	State  json.RawMessage `json:"state,omitempty"`
	Status int             `json:"status,omitempty"`
	Body   json.RawMessage `json:"body,omitempty"`
}

// Fetch is the next request. JSON: Path (and Query) on a declared json
// source. Image: Path on a declared image source, or URL, an absolute address
// whose origin is that source's own; its bytes end the workflow.
type Fetch struct {
	Source string            `json:"source"`
	Path   string            `json:"path,omitempty"`
	Query  map[string]string `json:"query,omitempty"`
	URL    string            `json:"url,omitempty"`
	Image  bool              `json:"image,omitempty"`
}

// Credit accompanies a final image: author, licence and the page describing
// the image, as the module read them.
type Credit struct {
	Author  string `json:"author,omitempty"`
	License string `json:"license,omitempty"`
	Page    string `json:"page,omitempty"`
}

// Step is the module's answer: exactly one of Fetch or Missing. Credit is
// only allowed with a final image request.
type Step struct {
	Fetch   *Fetch          `json:"fetch,omitempty"`
	Credit  *Credit         `json:"credit,omitempty"`
	Missing bool            `json:"missing,omitempty"`
	State   json.RawMessage `json:"state,omitempty"`
}

func text(s string, max int) bool { return len(s) <= max && utf8.ValidString(s) }

func (q Query) Validate() error {
	if !Ref.MatchString(q.Ref) || strings.Contains(q.Ref, "..") || len(q.State) > MaxState || len(q.State) > 0 && !json.Valid(q.State) || len(q.Body) > MaxBody || len(q.Body) > 0 && !json.Valid(q.Body) || q.Status != 0 && q.Status != 200 && q.Status != 404 {
		return errors.New("invalid visual query")
	}
	return nil
}

// Validate checks the step's form. The host checks the source, path and
// address against the package's transport profile.
func (s Step) Validate() error {
	bad := errors.New("invalid visual step")
	if len(s.State) > MaxState || len(s.State) > 0 && !json.Valid(s.State) || (s.Fetch == nil) == !s.Missing {
		return bad
	}
	if s.Missing {
		if s.Credit != nil {
			return bad
		}
		return nil
	}
	f := s.Fetch
	if len(f.Source) == 0 || len(f.Source) > 48 || len(f.Query) > MaxQuery || (f.Path == "") == (f.URL == "") || len(f.Path) > 512 || len(f.URL) > 2000 {
		return bad
	}
	for k, v := range f.Query {
		if !queryKey.MatchString(k) || !text(v, 512) || strings.ContainsAny(v, "\r\n") {
			return bad
		}
	}
	if f.URL != "" && (!f.Image || len(f.Query) != 0) {
		return bad
	}
	if f.Image && len(f.Query) != 0 {
		return bad
	}
	if s.Credit != nil {
		c := s.Credit
		if !f.Image || !text(c.Author, 300) || !text(c.License, 100) || len(c.Page) > 500 || strings.ContainsAny(c.Author+c.License, "\r\n<>") {
			return bad
		}
		if c.Page != "" {
			u, e := url.Parse(c.Page)
			if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
				return bad
			}
		}
	}
	return nil
}
