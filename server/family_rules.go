package main

// Business rules of media families that are still in the core. Each one is
// listed in docs/architecture/E2-AUDIT.md as remaining work to extract into
// its family (or to provide through an extension contract). Keeping them here,
// named and in one place, is not an extraction: it only makes them explicit.

// videoKind: used by acquisition, posters and the metadata queue.
func videoKind(kind string) bool { return kind == "films" || kind == "series" }

// seriesWorkMetadata (Séries family): metadata of an episode designates the
// whole series. The work takes the series title and drops episode-specific
// text (synopsis, cast, genres), which is never promoted to the series.
func seriesWorkMetadata(kind string, m Metadata) Metadata {
	if kind == "series" && m.Episode > 0 {
		m.Title = m.Series
		m.Overview = ""
		m.Cast = nil
		m.Genres = nil
	}
	return m
}
