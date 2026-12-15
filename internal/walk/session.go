package walk

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/andboson/pitpat/internal/mapillary"
)

// lookaheadM is how far past the walker the session keeps the path built and the photos prefetched.
const lookaheadM = 150.0

// Why Choose had no effect.
var (
	ErrNoJunction = errors.New("no junction waiting for a choice there")
	ErrTooLate    = errors.New("the walker already passed that junction")
)

// Step is one photo on the path and the meters walked to reach it.
type Step struct {
	ID   string  `json:"id"`
	CumM float64 `json:"cumM"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// Junction is the way-on choice at the path's last image, which the walker has not reached yet.
type Junction struct {
	Index    int                `json:"index"` // of the image in the path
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

// Session is one walk: a Walker and its Path, kept built ahead of the walker. Safe for concurrent use.
type Session struct {
	distance func() uint32 // the events stream's running total
	prefetch Prefetch
	bg       context.Context
	cancel   context.CancelFunc

	mu         sync.Mutex
	w          *mapillary.Walker
	p          *mapillary.Path
	base       uint32
	choices    map[int]string // junction index to the branch picked before arrival
	waiting    *Junction
	end        bool
	prefetched int               // images of the path already handed to prefetch
	fetching   []<-chan struct{} // prefetches Close waits for

	track tracker // has its own lock
}

// Config is what a walk starts from.
type Config struct {
	Walker   *mapillary.Walker
	ImageID  string
	Distance func() uint32 // the events stream's running total
	Prefetch Prefetch
}

// NewSession starts a walk at cfg.ImageID, counting distance from now. It outlives ctx; Close ends it.
func NewSession(ctx context.Context, cfg Config) (*Session, error) {
	p, err := cfg.Walker.Start(ctx, cfg.ImageID)
	if err != nil {
		return nil, fmt.Errorf("start walk: %w", err)
	}

	bg, cancel := context.WithCancel(context.WithoutCancel(ctx))

	return &Session{
		distance: cfg.Distance, prefetch: cfg.Prefetch, bg: bg, cancel: cancel,
		w: cfg.Walker, p: p, base: cfg.Distance(), choices: map[int]string{},
	}, nil
}

// Close stops the session's background prefetching and waits for it to wind down.
func (s *Session) Close() {
	s.cancel()

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, done := range s.fetching {
		<-done
	}

	s.fetching = nil
}

// View extends the path lookaheadM past the walker, prefetches the photos ahead and returns the path from index from.
// It stops at a junction the walker hasn't reached; once reached, the picked or straightest branch is taken.
func (s *Session) View(ctx context.Context, from int) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	walked := s.walked()
	prev := s.waiting // kept if extend fails: the client was already shown it
	s.waiting = nil

	if err := s.extend(ctx, walked); err != nil {
		s.waiting = prev

		return View{}, err
	}

	if ahead := s.ahead(walked); ahead > s.prefetched && s.bg.Err() == nil {
		ids := make([]string, 0, ahead-s.prefetched)
		for _, im := range s.p.Images[s.prefetched:ahead] {
			ids = append(ids, im.ID)
		}

		if done := s.prefetch(s.bg, ids); done != nil {
			s.fetching = append(s.fetching, done)
		}

		s.prefetched = ahead
	}

	from = min(max(from, 0), len(s.p.Images))
	steps := make([]Step, 0, len(s.p.Images)-from)

	for _, im := range s.p.Images[from:] {
		steps = append(steps, Step{ID: im.ID, CumM: im.CumM, Lat: im.Lat, Lon: im.Lon})
	}

	return View{Steps: steps, From: from, BaseM: s.base, Junction: s.waiting, End: s.end}, nil
}

// Choose picks the branch (a Branch.Sequence) at the junction the last View reported at index. It has no effect,
// and says so (ErrTooLate), once the walker has reached the junction.
func (s *Session) Choose(index int, branch string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.waiting == nil || s.waiting.Index != index {
		return ErrNoJunction // none there, or the path went on past it
	}

	if s.walked() >= s.p.Images[index].CumM {
		return ErrTooLate
	}

	if !slices.ContainsFunc(s.waiting.Branches, func(b mapillary.Branch) bool { return b.Sequence == branch }) {
		return mapillary.ErrNoBranch
	}

	s.choices[index] = branch

	return nil
}

func (s *Session) walked() float64 {
	if d := s.distance(); d > s.base { // a counter reset reads as no progress
		return float64(d - s.base)
	}

	return 0
}

// ahead is the number of path images up to lookaheadM past the walker.
func (s *Session) ahead(walked float64) int {
	n, _ := slices.BinarySearchFunc(s.p.Images, walked+lookaheadM, func(im mapillary.PathImage, t float64) int {
		if im.CumM <= t {
			return -1
		}

		return 1
	})

	return n
}

func (s *Session) extend(ctx context.Context, walked float64) error {
	for !s.end && s.p.LengthM() < walked+lookaheadM {
		last := len(s.p.Images) - 1

		branches, err := s.w.Branches(ctx, s.p)
		if err != nil {
			return fmt.Errorf("find junction: %w", err)
		}

		pick, ok := s.choices[last]
		if len(branches) > 1 && !ok && walked < s.p.LengthM() {
			s.waiting = &Junction{Index: last, Branches: branches}

			return nil
		}

		if _, err := s.w.Next(ctx, s.p, pick); errors.Is(err, mapillary.ErrEndOfPath) {
			s.end = true
		} else if err != nil {
			return fmt.Errorf("extend path: %w", err) // the pick stays for the retry
		}

		delete(s.choices, last)
	}

	return nil
}
