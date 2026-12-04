package main

import (
	"context"
	"encoding/json"
	"errors"
	visual "mosaune/extensionkit/capabilities/visual/v1"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/transport"
	"net/url"
	"strings"
	"time"
)

// genericVisualTimeout bounds a whole image workflow, on top of each
// request's own timeout. A variable only so tests can shorten it.
var genericVisualTimeout = 20 * time.Second

var (
	errVisualMissing  = errors.New("Aucune image renseignée.")
	errVisualRefused  = errors.New("Étape d’image du module refusée par Mosaune.")
	errVisualTooLong  = errors.New("Recherche d’image trop longue : interrompue.")
	errVisualTooLarge = errors.New("Recherche d’image trop volumineuse : interrompue.")
	errVisualTooMany  = errors.New("Le module a dépassé le nombre d’étapes autorisé pour une image.")
)

// visualRef reports a workflow reference the installed package may resolve.
func visualRef(m packageformat.Manifest, ref string) bool {
	return m.Provider != nil && m.Provider.Visuals && visual.Ref.MatchString(ref) && !strings.Contains(ref, "..") && !strings.Contains(ref, "//")
}

// VisualImage runs the declared image workflow for one reference and returns
// the image with the credit the module read. Like every call, it stops on
// deactivation, consent withdrawal or package change and returns nothing; a
// JSON reply already cached by a finished step stays in the shared cache.
func (p *genericProvider) VisualImage(ctx context.Context, ref string) ([]byte, visual.Credit, error) {
	type image struct {
		data   []byte
		credit visual.Credit
	}
	out, err := providerResult(ctx, p, func(ctx context.Context) (image, error) {
		data, credit, err := p.runVisual(ctx, ref)
		return image{data, credit}, err
	})
	return out.data, out.credit, err
}

// runVisual executes the module's steps. The module chooses each request from
// the previous reply; the host checks it against the package's declared
// sources, executes it, and bounds steps, cumulative bytes and duration. The
// module never receives image bytes or credentials, and has no network
// service of its own during a step.
func (p *genericProvider) runVisual(ctx context.Context, ref string) ([]byte, visual.Credit, error) {
	var none visual.Credit
	m, _ := p.manifest()
	if !visualRef(m, ref) {
		return nil, none, errors.New("Image du fournisseur invalide.")
	}
	ctx, cancel := context.WithTimeoutCause(ctx, genericVisualTimeout, errVisualTooLong)
	defer cancel()
	data, credit, err := p.visualSteps(ctx, ref)
	if err != nil {
		// Once the workflow's context is interrupted, any step may fail with a
		// derived error (engine start, settings read, request): report the
		// interruption itself, whether the deadline or the caller's cause
		// (deactivation, consent, package change). An uninterrupted context
		// keeps the step's own error (#14).
		if cause := context.Cause(ctx); cause != nil {
			return nil, none, cause
		}
		return nil, none, err
	}
	return data, credit, nil
}

// visualSteps runs the bounded step loop under the workflow's context.
func (p *genericProvider) visualSteps(ctx context.Context, ref string) ([]byte, visual.Credit, error) {
	var none visual.Credit
	q := visual.Query{Ref: ref}
	total := 0
	for range visual.MaxSteps {
		var pack packageformat.Package
		var profile transport.Profile
		raw, err := p.call(ctx, visual.Capability, visual.Operation, func(t transport.Profile, current packageformat.Package) (any, error) {
			// The package may have changed since the reference was checked.
			if !visualRef(current.Manifest, ref) {
				return nil, errVisualRefused
			}
			pack, profile = current, t
			return q, nil
		}, 0)
		if err != nil {
			return nil, none, err
		}
		var step visual.Step
		if protocol.DecodeOne(raw, &step) != nil || step.Validate() != nil {
			return nil, none, errVisualRefused
		}
		if step.Missing {
			return nil, none, errVisualMissing
		}
		f := step.Fetch
		source, err := profile.Source(f.Source)
		if err != nil {
			return nil, none, errVisualRefused
		}
		if f.Image {
			call, err := p.visualImageCall(source, f)
			if err != nil {
				return nil, none, err
			}
			data, status, err := fetchProviderHTTP(ctx, call)
			if status == 404 {
				// The module chooses its fallback, if any.
				q = visual.Query{Ref: ref, State: step.State, Status: 404}
				continue
			}
			if err != nil {
				return nil, none, err
			}
			credit := none
			if step.Credit != nil {
				credit = *step.Credit
			}
			return data, credit, nil
		}
		if source.Format != "json" {
			return nil, none, errVisualRefused
		}
		request, _ := json.Marshal(map[string]any{"source": f.Source, "path": f.Path, "query": f.Query})
		body, err := p.fetch(ctx, pack, profile, "get", request)
		var status *providerHTTPStatusError
		switch {
		case errors.As(err, &status) && status.Status == 404:
			q = visual.Query{Ref: ref, State: step.State, Status: 404}
			continue
		case err != nil:
			return nil, none, err
		}
		total += len(body)
		if len(body) > visual.MaxBody || total > visual.MaxTotalBytes {
			return nil, none, errVisualTooLarge
		}
		q = visual.Query{Ref: ref, State: step.State, Status: 200, Body: body}
	}
	return nil, none, errVisualTooMany
}

// visualImageCall prepares the final image request: a path on a declared
// image source, or an absolute address under that source's own base address
// (as found in a reply). Never another origin, a query or a credential.
func (p *genericProvider) visualImageCall(source transport.Source, f *visual.Fetch) (providerHTTPCall, error) {
	if source.Format != "image" || source.Auth != "" {
		return providerHTTPCall{}, errVisualRefused
	}
	if f.URL == "" {
		return p.genericSourceCall(source, f.Path, nil, "")
	}
	u, err := url.Parse(f.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(f.URL, "#") || !strings.HasPrefix(f.URL, source.BaseURL+"/") || strings.Contains(u.Path, "/../") || strings.HasSuffix(u.Path, "/..") || strings.ContainsAny(f.URL, "\\\r\n") {
		return providerHTTPCall{}, errVisualRefused
	}
	call, err := p.genericSourceCall(source, "/", nil, "")
	if err != nil {
		return call, err
	}
	call.URL, call.CacheKey = f.URL, ""
	return call, nil
}
