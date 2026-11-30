// This contributor example is not linked into the server. Install the archive
// to use it. Its intentionally visible prefix proves which module did the work.
package main

import (
	recognition "mosaune/extensionkit/capabilities/recognition/v2"
	"mosaune/extensionkit/modules/recognizer"
	"path"
	"strings"
)

func main() {
	recognizer.Serve(recognition.Formats{Extensions: []string{".mkv", ".mp4"}}, func(p string) recognition.Item {
		name := strings.TrimSuffix(path.Base(p), path.Ext(p))
		if len(name) > 100 {
			name = "Film de démonstration"
		}
		title := "Exemple — " + strings.ReplaceAll(name, ".", " ")
		// Version 2 decision: each film is its own work, searched by its title.
		return recognition.Item{Title: title, Work: &recognition.Work{Title: title}, Identification: recognition.Automatic}
	})
}
