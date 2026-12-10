// Package web a felület binárisba ágyazott fájljait tartalmazza.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var files embed.FS

// Static a felület fájljai; az index.html a gyökérben van.
func Static() fs.FS {
	sub, err := fs.Sub(files, "static")
	if err != nil {
		panic(err) // a beágyazott mappa mindig létezik
	}
	return sub
}
