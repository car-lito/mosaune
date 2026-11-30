// Package recognition (v2) adds the family's explicit decisions about the work
// a file belongs to. A version 1 reply carries no decision: the host never
// infers one from absent fields. It never grants filesystem access.
package recognition

import (
	"errors"
	"strings"
	"unicode/utf8"

	v1 "mosaune/extensionkit/capabilities/recognition/v1"
)

const Capability = "media.recognition.v2"
const BatchSize = v1.BatchSize

type Formats = v1.Formats
type Query = v1.Query

// Identification states who may link the file to a work.
const (
	// Automatic: the host may search Work.Title and link an exact match.
	Automatic = "automatic"
	// Manual: never searched automatically; an explicit user or trusted
	// acquisition choice may still identify the file.
	Manual = "manual"
	// Local: the file keeps its local record; no identification at all,
	// neither automatic nor manual.
	Local = "local"
)

// Work describes the work the file belongs to.
type Work struct {
	// Title to search for that work. Required with Automatic.
	Title string `json:"title,omitempty"`
	// Part: the file is one part of the work (an episode of a series). Its
	// own text (title, synopsis, people, genres) never describes the work.
	Part bool `json:"part,omitempty"`
}

type Item struct {
	Accepted   bool   `json:"accepted"`
	Title      string `json:"title,omitempty"`
	Year       int    `json:"year,omitempty"`
	Series     string `json:"series,omitempty"`
	Season     int    `json:"season,omitempty"`
	Episode    int    `json:"episode,omitempty"`
	EpisodeEnd int    `json:"episodeEnd,omitempty"`
	// Both are required for an accepted file.
	Work           *Work  `json:"work,omitempty"`
	Identification string `json:"identification,omitempty"`
}

// Items correspond by position, never by a path chosen by the extension.
type Result struct {
	Items []Item `json:"items"`
}

func (v Item) base() v1.Item {
	return v1.Item{Accepted: v.Accepted, Title: v.Title, Year: v.Year, Series: v.Series, Season: v.Season, Episode: v.Episode, EpisodeEnd: v.EpisodeEnd}
}

func (r Result) Validate(q Query, f Formats) error {
	base := v1.Result{Items: make([]v1.Item, len(r.Items))}
	for i, v := range r.Items {
		base.Items[i] = v.base()
	}
	if err := base.Validate(q, f); err != nil {
		return err
	}
	for _, v := range r.Items {
		if !v.Accepted {
			if v.Work != nil || v.Identification != "" {
				return errors.New("decision on rejected file")
			}
			continue
		}
		if v.Work == nil {
			return errors.New("missing work decision")
		}
		t := v.Work.Title
		if !utf8.ValidString(t) || len(t) > 4096 || strings.ContainsAny(t, "\x00\r\n") || t != "" && strings.TrimSpace(t) == "" {
			return errors.New("invalid work title")
		}
		switch v.Identification {
		case Automatic:
			if t == "" {
				return errors.New("automatic identification needs a work title")
			}
		case Manual, Local:
		default:
			return errors.New("invalid identification")
		}
	}
	return nil
}

// Upgrade converts a version 1 reply. Its items carry no decision (Work is
// nil and Identification empty): absence of support, not a choice.
func Upgrade(r v1.Result) Result {
	out := Result{Items: make([]Item, len(r.Items))}
	for i, v := range r.Items {
		out.Items[i] = Item{Accepted: v.Accepted, Title: v.Title, Year: v.Year, Series: v.Series, Season: v.Season, Episode: v.Episode, EpisodeEnd: v.EpisodeEnd}
	}
	return out
}
