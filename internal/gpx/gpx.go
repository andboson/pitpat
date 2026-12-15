// Package gpx writes a walk as a GPX 1.1 track.
package gpx

import (
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"time"
)

// Creator is the creator attribute GPX 1.1 requires.
const Creator = "pitpat (https://github.com/andboson/pitpat)"

// Point is one position at one time.
type Point struct {
	Lat, Lon float64
	Time     time.Time
}

type file struct {
	XMLName xml.Name `xml:"http://www.topografix.com/GPX/1/1 gpx"`
	Version string   `xml:"version,attr"`
	Creator string   `xml:"creator,attr"`
	Track   track    `xml:"trk"`
}

type track struct {
	Name string  `xml:"name"`
	Seg  segment `xml:"trkseg"`
}

type segment struct {
	Points []trkpt `xml:"trkpt"`
}

type trkpt struct {
	Lat  string `xml:"lat,attr"`
	Lon  string `xml:"lon,attr"`
	Time string `xml:"time"`
}

// Write writes pts, in order, as one track named name.
func Write(w io.Writer, name string, pts []Point) error {
	f := file{Version: "1.1", Creator: Creator, Track: track{Name: name}}

	for _, p := range pts {
		f.Track.Seg.Points = append(f.Track.Seg.Points, trkpt{
			Lat:  strconv.FormatFloat(p.Lat, 'f', -1, 64),
			Lon:  strconv.FormatFloat(p.Lon, 'f', -1, 64),
			Time: p.Time.UTC().Format(time.RFC3339),
		})
	}

	if _, err := io.WriteString(w, xml.Header); err != nil {
		return fmt.Errorf("write gpx: %w", err)
	}

	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")

	if err := enc.Encode(f); err != nil {
		return fmt.Errorf("write gpx: %w", err)
	}

	return nil
}
