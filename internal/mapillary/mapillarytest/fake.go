// Package mapillarytest is a fake Mapillary Graph API over a fixed set of images, for tests of code that walks.
package mapillarytest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/andboson/pitpat/internal/mapillary"
)

// MetersPerDeg is meters per degree of latitude; Line steps in it.
const MetersPerDeg = 111_320.0

// Road is a straight run of images: N of sequence Seq (named like "A0".."A8" for "seqA"), StepM meters apart, from
// (Lat, Lon) in the direction of the vector (North, East). Lon steps assume Lat is near 51.5 degrees.
type Road struct {
	Seq         string
	Lat, Lon    float64
	North, East float64
	StepM       float64
	N           int
}

// Line lays out the images of r.
func Line(r Road) []mapillary.Image {
	seq, lat, lon, north, east, stepM := r.Seq, r.Lat, r.Lon, r.North, r.East, r.StepM

	out := make([]mapillary.Image, r.N)
	for i := range out {
		out[i] = mapillary.Image{
			ID: fmt.Sprintf("%s%d", strings.TrimPrefix(seq, "seq"), i), Sequence: seq,
			Lat: lat + float64(i)*north*stepM/MetersPerDeg,
			Lon: lon + float64(i)*east*stepM/MetersPerDeg*1.6, // 1.6 = 1/cos(51.5 degrees)
		}
	}

	return out
}

// Client returns a client for a fake server holding images; it accepts any token.
func Client(t *testing.T, images ...[]mapillary.Image) *mapillary.Client {
	t.Helper()

	all := slices.Concat(images...)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := serve(all, r)
		if out == nil {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)

	return &mapillary.Client{HTTP: srv.Client(), BaseURL: srv.URL, TileURL: srv.URL}
}

func record(im mapillary.Image) map[string]any {
	return map[string]any{
		"id": im.ID, "sequence": im.Sequence, "compass_angle": im.CompassAngle,
		"geometry": map[string]any{"type": "Point", "coordinates": [2]float64{im.Lon, im.Lat}},
	}
}

func serve(all []mapillary.Image, r *http.Request) any {
	q := r.URL.Query()

	switch r.URL.Path {
	case "/image_ids":
		ids := []map[string]string{}

		for _, im := range all {
			if im.Sequence == q.Get("sequence_id") {
				ids = append(ids, map[string]string{"id": im.ID})
			}
		}

		return map[string]any{"data": ids}
	case "/images":
		return map[string]any{"data": byIDs(all, q)}
	}

	for _, im := range all {
		if "/"+im.ID == r.URL.Path {
			return record(im)
		}
	}

	return nil
}

// byIDs answers an image_ids query; without ids it is a bbox query, and the whole network is "near".
func byIDs(all []mapillary.Image, q url.Values) []map[string]any {
	want := strings.Split(q.Get("image_ids"), ",")
	data := []map[string]any{}

	for _, im := range all {
		if !q.Has("image_ids") || slices.Contains(want, im.ID) {
			data = append(data, record(im))
		}
	}

	return data
}
