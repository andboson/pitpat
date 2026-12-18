package server

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"

	"github.com/andboson/pitpat/internal/mapillary"
)

const (
	// The Generated world asks for heights on a grid: at most this many samples a side, this far apart.
	maxGridSide    = 256
	maxGridStepDeg = 0.001
	maxMercatorLat = 85.0
)

// cover answers GET /api/walk/cover?lat=&lon=: the land cover around the point, which a Generated walk draws.
func (k *walks) cover(w http.ResponseWriter, r *http.Request) {
	at, ok := parsePoint(r.URL.Query())
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	areas, partial, err := k.paths.Cover(r.Context(), at, nearbyM)
	if err != nil {
		k.pathFailed(w, "land cover failed", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"areas": areas, "partial": partial})
}

// maxSkylineM is the farthest buildings may be asked for: the skyline a Generated walk shows past its haze.
const maxSkylineM = 1000.0

// buildings answers GET /api/walk/buildings?lat=&lon=&radius=: the buildings around the point, which a Generated walk
// draws; radius (nearbyM to maxSkylineM metres, nearbyM when left out) reaches further for the skyline.
func (k *walks) buildings(w http.ResponseWriter, r *http.Request) {
	at, ok := parsePoint(r.URL.Query())
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	radius := nearbyM

	if raw := r.URL.Query().Get("radius"); raw != "" {
		m, err := strconv.ParseFloat(raw, 64)
		if err != nil || m < nearbyM || m > maxSkylineM {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

			return
		}

		radius = m
	}

	found, partial, err := k.paths.Buildings(r.Context(), at, radius)
	if err != nil {
		k.pathFailed(w, "buildings failed", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"buildings": found, "partial": partial})
}

// trees answers GET /api/walk/trees?lat=&lon=: the mapped trees around the point, which a Generated walk grows.
func (k *walks) trees(w http.ResponseWriter, r *http.Request) {
	at, ok := parsePoint(r.URL.Query())
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	found, partial, err := k.paths.Trees(r.Context(), at, nearbyM)
	if err != nil {
		k.pathFailed(w, "trees failed", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"trees": found, "partial": partial})
}

// elevation answers GET /api/walk/elevation?lat=&lon=&dlat=&dlon=&rows=&cols=: the ground's height in meters on the
// grid with its south-west sample at lat, lon, row by row from the south, each from the west.
func (k *walks) elevation(w http.ResponseWriter, r *http.Request) {
	points, ok := parseGrid(r.URL.Query())
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	heights, err := k.ground.Heights(r.Context(), points)
	if errors.Is(err, context.Canceled) {
		w.WriteHeader(statusClientClosed)

		return
	}

	if err != nil {
		slog.Warn("elevation failed", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "elevation_unavailable"})

		return
	}

	for i, h := range heights {
		heights[i] = math.Round(h*10) / 10 // the data is no finer
	}

	writeJSON(w, http.StatusOK, map[string]any{"heights": heights})
}

// parseGrid lists the sample points the parameters name.
func parseGrid(v url.Values) ([]mapillary.Point, bool) {
	sw, ok := parsePoint(v)
	dLat, latOK := parseStep(v.Get("dlat"))
	dLon, lonOK := parseStep(v.Get("dlon"))
	rows, rowsOK := parseSide(v.Get("rows"))
	cols, colsOK := parseSide(v.Get("cols"))
	north := sw.Lat + float64(rows-1)*dLat

	// the rows lie from sw.Lat to north, so these are the two that can be too far from the equator
	if !ok || !latOK || !lonOK || !rowsOK || !colsOK || !within(max(-sw.Lat, north), maxMercatorLat) {
		return nil, false
	}

	out := make([]mapillary.Point, 0, rows*cols)

	for row := range rows {
		for col := range cols {
			out = append(out, mapillary.Point{Lat: sw.Lat + float64(row)*dLat, Lon: sw.Lon + float64(col)*dLon})
		}
	}

	return out, true
}

func parseStep(raw string) (float64, bool) {
	d, err := strconv.ParseFloat(raw, 64)

	return d, err == nil && d > 0 && d <= maxGridStepDeg
}

func parseSide(raw string) (int, bool) {
	n, err := strconv.Atoi(raw)

	return n, err == nil && n >= 1 && n <= maxGridSide
}
