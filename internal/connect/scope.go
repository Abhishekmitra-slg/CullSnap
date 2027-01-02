package connect

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/connection"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"cullsnap/internal/review"
	"cullsnap/internal/trace"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	// runLength is how long the calls of a connection on one folder count as one
	// run of the record.
	runLength = time.Hour
	// touchEvery keeps "last used" from writing the database with every call.
	touchEvery = time.Minute
)

// ScopeStore is what the scopes of connections need of the database.
type ScopeStore interface {
	PermissionRules(origin permission.Origin, callerID string) ([]permission.Rule, error)
	StartRun(run trace.NewRun) (trace.By, error)
	EndRun(by trace.By, outcome trace.Outcome, photos int) error
	SaveAgentAction(run int64, action, decision string, photos int, result string) error
}

// ScopesConfig says what the scopes work with.
type ScopesConfig struct {
	Store  ScopeStore
	Review *review.Service
	// Connection returns the connection as it is now.
	Connection func(id string) (connection.Connection, bool)
	// Used notes that a connection was just used.
	Used func(id string, at time.Time)
	// Shown returns the folder the window shows, or "".
	Shown func() string
	// Recent returns the folders the person has opened.
	Recent func() ([]string, error)
	Now    func() time.Time // time.Now if nil
}

// Scopes keeps one Scope per connection. Limits and ids belong to the connection
// and not to a socket, so that connecting again resets neither.
type Scopes struct {
	cfg ScopesConfig

	mu     sync.Mutex
	byID   map[string]*Scope
	gone   []*Scope // forgotten, but a call of theirs may still run
	closed bool
}

// NewScopes returns the scopes of all connections.
func NewScopes(cfg ScopesConfig) *Scopes {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Scopes{cfg: cfg, byID: map[string]*Scope{}}
}

// For returns the scope of a connection.
func (s *Scopes) For(id string) (*Scope, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("CullSnap is closing")
	}
	if _, ok := s.cfg.Connection(id); !ok {
		return nil, ErrNoConnection
	}
	scope := s.byID[id]
	if scope == nil {
		scope = &Scope{
			cfg: &s.cfg, id: id, ids: actions.NewIDs(), runs: map[string]*run{}, open: map[int]openCall{},
			paths: looks{most: hangingLooks}, roots: looks{within: rootWait},
		}
		scope.Desk = s.cfg.Review.Desk(id, scope)
		s.byID[id] = scope
	}
	return scope, nil
}

// Forget ends what is kept of a connection that was removed.
func (s *Scopes) Forget(id string) {
	s.mu.Lock()
	scope := s.byID[id]
	delete(s.byID, id)
	if scope != nil {
		s.gone = append(s.gone, scope)
	}
	s.mu.Unlock()
	if scope != nil {
		scope.end()
	}
}

// EndOld ends the runs that have had their hour. Without it the record of a
// program that stopped calling would stay open.
func (s *Scopes) EndOld() {
	s.mu.Lock()
	scopes := slices.Collect(maps.Values(s.byID))
	s.mu.Unlock()
	now := s.cfg.Now()
	for _, scope := range scopes {
		scope.mu.Lock()
		scope.retire(now)
		scope.mu.Unlock()
	}
}

// Close ends every scope and its runs, after waiting until ctx ends for the
// calls that still run: a caller is answered before such a call is over. Those
// left are recorded as unfinished and write nothing later. Call it after the
// Manager was closed and before the database is.
func (s *Scopes) Close(ctx context.Context) {
	s.mu.Lock()
	s.closed = true
	scopes := append(slices.Collect(maps.Values(s.byID)), s.gone...)
	s.byID, s.gone = map[string]*Scope{}, nil
	s.mu.Unlock()
	for _, scope := range scopes {
		scope.end()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, scope := range scopes {
			scope.calling.Wait()
		}
	}()
	select {
	case <-done:
	case <-ctx.Done():
		for _, scope := range scopes {
			scope.abandon()
		}
	}
}

// Scope is what belongs to one connection: what it may do, on which folder, how
// much of it and the record of it.
type Scope struct {
	*review.Desk

	cfg *ScopesConfig
	id  string
	// ids is one table for all folders, so that an id of one folder never names
	// a photo of another.
	ids *actions.IDs
	// The looks at the folders a program names, and at the permitted ones.
	paths, roots looks

	mu                     sync.Mutex
	over                   bool
	calls, pictures, marks lastHour
	running                int
	calling                sync.WaitGroup // the calls that have not ended
	open                   map[int]openCall
	lastCall               int
	runs                   map[string]*run
	touched                time.Time
}

// openCall is a call that has no line in the record yet.
type openCall struct {
	action string
	run    *run
}

// run is the record of the calls on one folder within an hour.
type run struct {
	dir     string
	by      trace.By
	started time.Time
	active  int // calls that still write to it
	photos  int
	retired bool
}

type callKey struct{}

var (
	_ actions.Scope   = (*Scope)(nil)
	_ actions.Desk    = (*Scope)(nil)
	_ actions.Placer  = (*Scope)(nil)
	_ actions.Named   = (*Scope)(nil)
	_ actions.Bounded = (*Scope)(nil)
	_ actions.Watcher = (*Scope)(nil)
	_ review.Turn     = (*Scope)(nil)
)

// current returns the connection, if it may still be served.
func (s *Scope) current() (connection.Connection, error) {
	c, ok := s.cfg.Connection(s.id)
	switch {
	case !ok || !c.Enabled:
		return c, actions.Errorf(actions.CodeRefused, "the person has paused or removed this connection. Do not try again")
	case c.ConsentVersion != ConsentVersion:
		return c, actions.Errorf(actions.CodeRefused, "the person has to agree again in CullSnap's Settings before this program goes on")
	}
	return c, nil
}

// Caller implements actions.Scope.
func (s *Scope) Caller() actions.Caller {
	c, _ := s.cfg.Connection(s.id)
	return actions.Caller{ID: s.id, Kind: actions.Outside, Name: c.Name}
}

// Check implements actions.Scope. It counts the call.
func (s *Scope) Check(context.Context) error {
	if _, err := s.current(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return actions.Errorf(actions.CodeRefused, "this connection has ended")
	}
	if !s.calls.take(s.cfg.Now(), 1, callsPerHour) {
		return actions.Errorf(actions.CodeLimit, "the limit of %d calls an hour is reached, try again later", callsPerHour)
	}
	return nil
}

// Names implements actions.Named: a script works with files, and the person
// consents to that when they connect it.
func (s *Scope) Names() bool { return true }

// Rules implements actions.Scope.
func (s *Scope) Rules(context.Context) ([]permission.Rule, error) {
	rules, err := s.cfg.Store.PermissionRules(permission.Connection, s.id)
	if err != nil {
		return nil, fmt.Errorf("failed to read the permissions of a connection: %w", err)
	}
	return rules, nil
}

// allowed returns dir as CullSnap knows it, if the connection may see it now.
func (s *Scope) allowed(ctx context.Context, dir string) (known string, ok bool, err error) {
	c, err := s.current()
	if err != nil {
		return "", false, err
	}
	return s.find(ctx, &c, dir)
}

// Permitted implements actions.Bounded. A folder that cannot be looked at now
// counts as not permitted.
func (s *Scope) Permitted(ctx context.Context, dir string) bool {
	_, ok, err := s.allowed(ctx, filepath.Clean(dir))
	return err == nil && ok
}

// Place implements actions.Scope.
func (s *Scope) Place(ctx context.Context) actions.Place {
	place, err := s.PlaceAt(ctx, "")
	if err != nil {
		logger.Log.Debug("connect: no folder", slog.String("connection", s.id), slog.Any("error", err))
		return actions.Place{IDs: s.ids}
	}
	return place
}

// PlaceAt implements actions.Placer.
func (s *Scope) PlaceAt(ctx context.Context, folder string) (actions.Place, error) {
	place := actions.Place{IDs: s.ids}
	dir := folder
	if dir == "" {
		if dir = s.cfg.Shown(); dir == "" {
			return place, nil
		}
	} else if !filepath.IsAbs(dir) {
		return place, actions.Errorf(actions.CodeInvalid, "folder is the full path of a folder")
	}
	known, ok, err := s.allowed(ctx, filepath.Clean(dir))
	switch {
	case err != nil:
		return place, err
	case !ok && folder != "":
		return place, actions.Errorf(actions.CodeRefused, "this program may not see that folder, or there is none. "+
			"The person can show it in CullSnap, or add it to the connection in Settings")
	}
	place.Folder = known
	return place, nil
}

// Usage implements actions.Scope. Nothing records the files of a move or an
// export yet, so for those it says that the count is unknown, and the gate asks
// the person whatever they had allowed.
func (s *Scope) Usage(_ context.Context, group permission.Group) (permission.Usage, error) {
	if group == permission.Move || group == permission.Export {
		return permission.Usage{FilesToday: -1}, nil
	}
	return permission.Usage{}, nil
}

// Began implements actions.Watcher: it holds the call to the limits, and no call
// runs that cannot be recorded.
func (s *Scope) Began(ctx context.Context, spec actions.Spec, dir string) (context.Context, func(actions.Ended), error) {
	c, err := s.current()
	if err != nil {
		return nil, nil, err
	}
	now := s.cfg.Now()

	r, number, reserved, used, err := s.admit(&c, spec, dir, now)
	if err != nil {
		return nil, nil, err
	}
	// Outside s.mu: it takes the Manager's lock, which is held while a scope may
	// be ended.
	if used && s.cfg.Used != nil {
		s.cfg.Used(s.id, now)
	}

	return context.WithValue(ctx, callKey{}, r), func(ended actions.Ended) {
		defer s.calling.Done()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.running--
		if reserved > 0 {
			s.pictures.giveBack(now, reserved-ended.Pictures)
		}
		// A call that outlived the app's patience was written down as unfinished.
		if _, open := s.open[number]; !open {
			return
		}
		delete(s.open, number)
		result := "ok"
		if ended.Failed {
			result = "failed"
		}
		s.save(r, spec.ID, string(ended.Verdict), ended.Pictures, result)
		r.active--
		r.photos += ended.Pictures
		s.close(r)
	}, nil
}

// save writes down one call. s.mu is held.
func (s *Scope) save(r *run, action, decision string, pictures int, result string) {
	if err := s.cfg.Store.SaveAgentAction(r.by.Run(), action, decision, pictures, result); err != nil {
		logger.Log.Warn("connect: a call was not recorded", slog.String("connection", s.id), slog.Any("error", err))
	}
}

// abandon records the calls that still run as unfinished and ends their runs.
func (s *Scope) abandon() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for number, call := range s.open {
		delete(s.open, number)
		s.save(call.run, call.action, "", 0, "unfinished")
		call.run.active--
		s.close(call.run)
	}
}

// admit holds a call to the limits and finds its run. used says that the use of
// the connection is to be noted.
func (s *Scope) admit(c *connection.Connection, spec actions.Spec, dir string, now time.Time) (r *run, number, reserved int, used bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return nil, 0, 0, false, actions.Errorf(actions.CodeRefused, "this connection has ended")
	}
	if s.running >= callsAtOnce {
		return nil, 0, 0, false, actions.Errorf(actions.CodeBusy, "%d calls run at once already, wait for one to end", callsAtOnce)
	}
	if reserved = spec.Pictures; reserved > 0 {
		if !s.pictures.take(now, reserved, picturesPerHour) {
			return nil, 0, 0, false, actions.Errorf(actions.CodeLimit, "the limit of %d pictures an hour is reached, try again later", picturesPerHour)
		}
	}
	r, err = s.runFor(c, dir, now)
	if err != nil {
		s.pictures.giveBack(now, reserved)
		return nil, 0, 0, false, err
	}
	s.running++
	s.calling.Add(1)
	r.active++
	// Together with the place taken: what Close gives up on is written down.
	s.lastCall++
	s.open[s.lastCall] = openCall{action: spec.ID, run: r}
	used = now.Sub(s.touched) >= touchEvery
	if used {
		s.touched = now
	}
	return r, s.lastCall, reserved, used, nil
}

// runFor returns the run that calls on dir belong to now. s.mu is held.
func (s *Scope) runFor(c *connection.Connection, dir string, now time.Time) (*run, error) {
	s.retire(now)
	if r := s.runs[dir]; r != nil {
		return r, nil
	}
	by, err := s.cfg.Store.StartRun(trace.NewRun{
		Source: trace.Source{Kind: trace.KindConnection, Ref: c.ID, Name: c.Name},
		Kind:   trace.RunConnection, Dir: dir,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to record the call: %w", err)
	}
	r := &run{dir: dir, by: by, started: now}
	s.runs[dir] = r
	return r, nil
}

// retire ends the runs that have had their hour. s.mu is held.
func (s *Scope) retire(now time.Time) {
	for key, r := range s.runs {
		if now.Sub(r.started) >= runLength {
			delete(s.runs, key)
			r.retired = true
			s.close(r)
		}
	}
}

// close ends a retired run once no call writes to it. s.mu is held.
func (s *Scope) close(r *run) {
	if !r.retired || r.active > 0 {
		return
	}
	if err := s.cfg.Store.EndRun(r.by, trace.OutcomeDone, r.photos); err != nil {
		logger.Log.Warn("connect: the end of a run was not recorded", slog.String("connection", s.id), slog.Any("error", err))
	}
	if err := s.cfg.Review.EndTurn(r.by.Run()); err != nil {
		logger.Log.Warn("connect: the suggestions of a run were not recorded", slog.String("connection", s.id), slog.Any("error", err))
	}
}

func (s *Scope) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.over = true
	s.cfg.Review.Requests().Close(s.id)
	for key, r := range s.runs {
		delete(s.runs, key)
		r.retired = true
		s.close(r)
	}
}

// Now implements review.Turn.
func (s *Scope) Now(ctx context.Context) (review.Acting, error) {
	r, ok := ctx.Value(callKey{}).(*run)
	if !ok {
		return review.Acting{}, actions.Errorf(actions.CodeRefused, "this call is over")
	}
	if _, err := s.current(); err != nil {
		return review.Acting{}, err
	}
	if err := ctx.Err(); err != nil {
		return review.Acting{}, fmt.Errorf("the call was ended: %w", err)
	}
	// The person can take the folder away while a call runs.
	folder, _, err := s.allowed(ctx, r.dir)
	if err != nil {
		return review.Acting{}, err
	}
	return review.Acting{By: r.by, Kind: trace.KindConnection, Ref: s.id, Folder: folder, PerRun: marksPerHour}, nil
}

// Mark implements actions.Desk, within the hour's limit of marks.
func (s *Scope) Mark(ctx context.Context, folder string, direct bool, marks []actions.NewMark) (actions.Marked, error) {
	s.mu.Lock()
	files := 0
	for i := range marks {
		files += len(marks[i].Files)
	}
	taken := s.cfg.Now()
	ok := s.marks.take(taken, files, marksPerHour)
	s.mu.Unlock()
	if !ok {
		return actions.Marked{}, actions.Errorf(actions.CodeLimit, "the limit of marks on %d files an hour is reached, try again later", marksPerHour)
	}
	marked, err := s.Desk.Mark(ctx, folder, direct, marks)
	if err != nil {
		s.mu.Lock()
		s.marks.giveBack(taken, files)
		s.mu.Unlock()
		return actions.Marked{}, fmt.Errorf("failed to mark for a connection: %w", err)
	}
	return marked, nil
}

// Offer implements actions.Desk. The window has no place yet for the offer of a
// connected program, and one that nobody sees must not be reported as made.
func (s *Scope) Offer(context.Context, string, []string) error {
	return actions.Errorf(actions.CodeRefused, "CullSnap can't show photos for a connected program yet. Name them to the person instead")
}
