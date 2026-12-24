package walk

import (
	"context"
	"fmt"
	"slices"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm"
)

// Kind is what a walk follows.
type Kind string

// The kinds of walk.
const (
	Photo     Kind = "photo"     // through Mapillary images
	Generated Kind = "generated" // along mapped OpenStreetMap ways
	Trail     Kind = "trail"     // round the hand-designed trail, which is nowhere on Earth
)

// TrailM is the length of a lap of a hand-designed trail in meters; the land modules in web/static are as long.
const TrailM = 1000.0

// TrailNames are the hand-designed trails by name, in the order the start screen offers them. Each is a lap of
// TrailM meters, and web/static draws it from its own trail-<name> module.
var TrailNames = []string{"lake", "canyon"}

// TrailKnown reports whether name is one of the TrailNames.
func TrailKnown(name string) bool { return slices.Contains(TrailNames, name) }

//go:generate mockgen -source=$GOFILE -destination=mock_route_test.go -package=walk

// Route is the way a walk follows. Not safe for concurrent use.
type Route interface {
	// Steps is the path so far, from the start; it only ever grows and is never empty.
	Steps() []Step
	// Branches lists the ways on from the path's end when there is more than one.
	Branches(ctx context.Context) ([]mapillary.Branch, error)
	// Next grows the path by one step, taking branch when set. It returns mapillary.ErrEndOfPath with no way left.
	Next(ctx context.Context, branch string) error
}

type photoRoute struct {
	w     *mapillary.Walker
	p     *mapillary.Path
	steps []Step
}

// PhotoRoute starts a route through Mapillary images at the one with the given id. With heading, degrees clockwise
// from north, the first step goes the way closest to it.
func PhotoRoute(ctx context.Context, w *mapillary.Walker, imageID string, heading *float64) (Route, error) {
	p, err := w.Start(ctx, imageID)
	if err != nil {
		return nil, fmt.Errorf("start walk: %w", err)
	}

	if heading != nil {
		p.Head(*heading)
	}

	return &photoRoute{w: w, p: p}, nil
}

func (r *photoRoute) Steps() []Step {
	for _, im := range r.p.Images[len(r.steps):] {
		r.steps = append(r.steps, Step{ID: im.ID, CumM: im.CumM, Lat: im.Lat, Lon: im.Lon})
	}

	return r.steps
}

func (r *photoRoute) Branches(ctx context.Context) ([]mapillary.Branch, error) {
	return r.w.Branches(ctx, r.p) //nolint:wrapcheck // Session adds the context
}

func (r *photoRoute) Next(ctx context.Context, branch string) error {
	_, err := r.w.Next(ctx, r.p, branch)

	return err //nolint:wrapcheck // Session adds the context
}

type mapRoute struct {
	*osm.Walker

	steps []Step
}

// GeneratedRoute is the route of a walk along mapped ways.
func GeneratedRoute(w *osm.Walker) Route { return &mapRoute{Walker: w} }

// Steps has no image ids: there are no photos along mapped ways.
func (r *mapRoute) Steps() []Step {
	for _, p := range r.Points()[len(r.steps):] {
		r.steps = append(r.steps, Step{CumM: p.CumM, Lat: p.Lat, Lon: p.Lon, Bridge: p.Bridge})
	}

	return r.steps
}

type trailRoute struct{ steps []Step }

// TrailRoute is the route of a walk along the hand-designed trail: a step for each lap, as the page knows its bends.
func TrailRoute() Route { return &trailRoute{steps: []Step{{}}} }

func (r *trailRoute) Steps() []Step { return r.steps }

func (*trailRoute) Branches(context.Context) ([]mapillary.Branch, error) { return nil, nil }

// Next adds a lap: the trail is a loop, so there is always one more.
func (r *trailRoute) Next(context.Context, string) error {
	r.steps = append(r.steps, Step{CumM: float64(len(r.steps)) * TrailM})

	return nil
}
