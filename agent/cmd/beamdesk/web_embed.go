package main

import (
	"embed"
	"io/fs"
)

//go:embed all:webdist
var embeddedWebDist embed.FS

func embeddedWebFS() (fs.FS, error) {
	return fs.Sub(embeddedWebDist, "webdist")
}
