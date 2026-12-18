package walk

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/andboson/pitpat/internal/mapillary"
)

// lookaheadM is how far past the walker the session keeps the path built and any photos prefetched.
const lookaheadM = 150.0

// Why Choose had no effect.
var (
	ErrNoJunction = errors.New("no junction waiting for a choice there")
	ErrTooLate    = errors.New("the walker already passed that junction")
)

// Step is one point on the path (a photo in a Photo walk) and the meters walked to reach it.
type Step struct {
	ID   string  `json:"id"`
	CumM float64 `json:"cumM"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	// Bridge is the id of the bridge way the step to here is on, so the Generated world keeps to its deck.
	Bridge int64 `json:"bridge,omitempty"`
}

// Junction is the way-on choice at the path's last step, which the walker has not reached yet.
type Junction struct {
	Index    int                `json:"index"` // of the step in the path
	Branches []mapillary.Branch `json:"branches"`
}

// View is the path from some index on, as the player needs it.
type View struct {
	Steps    []Step    `json:"images"`
	From     int       `json:"from"`
	BaseM    uint32    `json:"baseM"`    // distance counter value (the events stream's) at the start of the walk
	Junction *Junction `json:"junction"` // set while the path waits at a junction the walker has yet to reach
	End      bool      `json:"end"`      // no unvisited way on: the last step is the end of the road
}

// Prefetch fills images into the cache in the background; imgcache.Cache.Prefetch fits.
type Prefetch func(ctx context.Context, ids []string) <-chan struct{}

// Session is one walk along a Route, kept built ahead of the walker. Safe for concurrent use.
type Session struct {
	kind     Kind
	distance func() uint32 // the events stream's running total
	prefetch Prefetch
	bg       context.Context
	cancel   context.CancelFunc

	mu         sync.Mutex
	route      Route
	base       uint32
	seen       uint32  // the distance counter at the last look
	progress   float64 // meters along the path: the belt's, times the speed-up of the view at the time
	speedUp    float64
	choices    map[int]string // junction index to the branch picked before arrival
	waiting    *Junction
	end        bool
	prefetched int               // steps of the path already handed to prefetch
	fetching   []<-chan struct{} // prefetches Close waits for

	track tracker // has its own lock
}

// Config is what a walk starts from.
type Config struct {
	Route    Route
	Kind     Kind
	Distance func() uint32 // the events stream's running total
	Prefetch Prefetch      // nil when there are no photos to fetch ahead
}

// NewSession starts a walk along cfg.Route, counting distance from now. It outlives ctx; Close ends it.
func NewSession(ctx context.Context, cfg Config) *Session {
	bg, cancel := context.WithCancel(context.WithoutCancel(ctx))

	base := cfg.Distance()

	return &Session{
		kind: cfg.Kind, distance: cfg.Distance, prefetch: cfg.Prefetch, bg: bg, cancel: cancel,
		route: cfg.Route, base: base, seen: base, choices: map[int]string{}, speedUp: 1,
	}
}

// Close aborts a path load in flight, stops the background prefetching and waits for it to wind down.
func (s *Session) Close() {
	s.cancel()

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, done := range s.fetching {
		<-done
	}

	s.fetching = nil
}

// View extends the path lookaheadM past the walker, prefetches any photos ahead and returns the path from index from.
// It stops at a junction the walker hasn't reached; once reached, the picked or straightest branch is taken.
func (s *Session) View(ctx context.Context, from int) (View, error) {
	// A load can take a minute with s.mu held: Close cancels it rather than waiting it out.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.bg, cancel)()

	s.mu.Lock()
	defer s.mu.Unlock()

	walked := s.walked()

	if err := s.advance(ctx, walked); err != nil {
		return View{}, err
	}

	steps := s.route.Steps()

	if ahead := s.ahead(walked); s.prefetch != nil && ahead > s.prefetched && s.bg.Err() == nil {
		ids := make([]string, 0, ahead-s.prefetched)
		for _, step := range steps[s.prefetched:ahead] {
			ids = append(ids, step.ID)
		}

		if done := s.prefetch(s.bg, ids); done != nil {
			s.fetching = append(s.fetching, done)
		}

		s.prefetched = ahead
	}

	from = min(max(from, 0), len(steps))

	return View{Steps: slices.Clone(steps[from:]), From: from, BaseM: s.base, Junction: s.waiting, End: s.end}, nil
}

// Choose picks the branch (a Branch.Sequence) at the junction the last View reported at index. It has no effect,
// and says so (ErrTooLate), once the walker has reached the junction.
func (s *Session) Choose(index int, branch string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.waiting == nil || s.waiting.Index != index {
		return ErrNoJunction // none there, or the path went on past it
	}

	if s.walked() >= s.route.Steps()[index].CumM {
		return ErrTooLate
	}

	if !slices.ContainsFunc(s.waiting.Branches, func(b mapillary.Branch) bool { return b.Sequence == branch }) {
		return mapillary.ErrNoBranch
	}

	s.choices[index] = branch

	return nil
}

// SetSpeedUp makes the walker cover the path times as fast as the belt runs, as the player's view does, so that the
// path is built and the junctions taken as far ahead as the view goes. It counts from now.
func (s *Session) SetSpeedUp(times float64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.walked() // what came before counts at the old speed
	s.speedUp = times
}

// walked is the meters along the path: the belt's distance, each meter worth the speed-up there was when it ran.
func (s *Session) walked() float64 {
	if d := s.distance(); d > s.seen {
		s.progress += float64(d-s.seen) * s.speedUp
		s.seen = d
	} else {
		s.seen = d // a counter reset reads as no progress
	}

	return s.progress
}

// ahead is the number of path steps up to lookaheadM past the walker.
func (s *Session) ahead(walked float64) int {
	n, _ := slices.BinarySearchFunc(s.route.Steps(), walked+lookaheadM, func(step Step, t float64) int {
		if step.CumM <= t {
			return -1
		}

		return 1
	})

	return n
}

func (s *Session) lengthM() float64 {
	steps := s.route.Steps()

	return steps[len(steps)-1].CumM
}

// advance extends the path, unless the session is closed: a closed one loads nothing more.
func (s *Session) advance(ctx context.Context, walked float64) error {
	if s.bg.Err() != nil {
		return nil
	}

	prev := s.waiting // kept if extend fails: the client was already shown it
	s.waiting = nil

	err := s.extend(ctx, walked)
	if err != nil {
		s.waiting = prev
	}

	return err
}

func (s *Session) extend(ctx context.Context, walked float64) error {
	for !s.end && s.lengthM() < walked+lookaheadM {
		last := len(s.route.Steps()) - 1

		branches, err := s.route.Branches(ctx)
		if err != nil {
			return fmt.Errorf("find junction: %w", err)
		}

		pick, ok := s.choices[last]
		if len(branches) > 1 && !ok && walked < s.lengthM() {
			s.waiting = &Junction{Index: last, Branches: branches}

			return nil
		}

		if err := s.route.Next(ctx, pick); errors.Is(err, mapillary.ErrEndOfPath) {
			s.end = true
		} else if err != nil {
			return fmt.Errorf("extend path: %w", err) // the pick stays for the retry
		}

		delete(s.choices, last)
	}

	return nil
}
