package mz

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"io/fs"
	"sync"
	"time"
)

// Copy $GOROOT/lib/time/zoneinfo.zip to refresh the public-domain IANA data.
// Importing time/tzdata alone would still let time.LoadLocation search the host.
//
//go:embed zoneinfo.zip
var zoneData []byte

// Index the archive once and parse each requested location at most once.
// Only archive entries get cache slots, even for untrusted zone names.
var zones = sync.OnceValue(func() map[string]func() (*time.Location, error) {
	archive, err := zip.NewReader(bytes.NewReader(zoneData), int64(len(zoneData)))
	if err != nil {
		panic(err) // Invalid embedded archive.
	}
	index := make(map[string]func() (*time.Location, error), len(archive.File))
	for _, file := range archive.File {
		index[file.Name] = sync.OnceValues(func() (*time.Location, error) {
			data, err := fs.ReadFile(archive, file.Name)
			if err != nil {
				return nil, err
			}
			return time.LoadLocationFromTZData(file.Name, data)
		})
	}
	return index
})
