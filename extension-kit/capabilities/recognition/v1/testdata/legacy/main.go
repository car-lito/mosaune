// Test fixture: a recognizer that only speaks media.recognition.v1, like a
// module published before version 2. It names episodes but declares no work
// decision. Built by scripts/project.mjs check; never shipped.
package main

import (
	recognition "mosaune/extensionkit/capabilities/recognition/v1"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/sdk"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
)

var episode = regexp.MustCompile(`(?i)^(.*?)[ ._-]*s(\d{1,2})e(\d{1,3})(?:-?e(\d{1,3}))?`)

func identify(p string) recognition.Item {
	base := strings.TrimSuffix(path.Base(p), path.Ext(p))
	item := recognition.Item{Accepted: true, Title: "Ancien — " + strings.ReplaceAll(base, ".", " ")}
	if m := episode.FindStringSubmatch(base); m != nil {
		item.Series = strings.TrimSpace(strings.ReplaceAll(m[1], ".", " "))
		item.Season, _ = strconv.Atoi(m[2])
		item.Episode, _ = strconv.Atoi(m[3])
		if m[4] != "" {
			item.EpisodeEnd, _ = strconv.Atoi(m[4])
		}
	}
	return item
}

func main() {
	formats := recognition.Formats{Extensions: []string{".mkv", ".mp4"}}
	handler := func(r protocol.Request) (any, *protocol.Failure) {
		fail := &protocol.Failure{Code: "invalid_recognition", Message: "Reconnaissance indisponible."}
		if r.Capability != recognition.Capability {
			return nil, fail
		}
		switch r.Operation {
		case "formats":
			return formats, nil
		case "recognize":
			var q recognition.Query
			if protocol.DecodeOne(r.Payload, &q) != nil || q.Validate() != nil {
				return nil, fail
			}
			out := recognition.Result{Items: make([]recognition.Item, len(q.Paths))}
			for i, p := range q.Paths {
				if formats.Accepts(p) {
					out.Items[i] = identify(p)
				}
			}
			return out, nil
		}
		return nil, fail
	}
	if err := sdk.Serve(os.Stdin, os.Stdout, handler); err != nil {
		os.Exit(1)
	}
}
