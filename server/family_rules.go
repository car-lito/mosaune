package main

// Business rules of media families that are still in the core. Each one is
// listed in docs/architecture/E2-AUDIT.md as remaining work to extract into
// its family (or to provide through an extension contract). Keeping them here,
// named and in one place, is not an extraction: it only makes them explicit.

// videoKind: used by acquisition and posters.
func videoKind(kind string) bool { return kind == "films" || kind == "series" }

// seriesQueueTitle (Séries family): the metadata queue searches an episode by
// its series title, and leaves a multi-episode file (EpisodeEnd > Episode)
// for review instead of matching it automatically. The same multi-episode
// rule guards applyProvider. Other kinds search by their own title.
func seriesQueueTitle(kind string, m Metadata) (title string, automatic bool) {
	title = m.Title
	if kind == "series" {
		title = m.Series
	}
	return title, m.EpisodeEnd <= m.Episode
}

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
