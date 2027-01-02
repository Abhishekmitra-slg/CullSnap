package app

import (
	"context"
	"cullsnap/internal/analysis"
	"cullsnap/internal/budget"
	"cullsnap/internal/describe"
	describeprovider "cullsnap/internal/describe/provider"
	"cullsnap/internal/jobs"
	"cullsnap/internal/llm"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/scanner"
	"cullsnap/internal/shots"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/vlm"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Photos are only ever sent by a run that the person confirmed. EstimateCloudRun
// keeps a ticket of what would be sent, and StartCloudRun and ContinueCloudRun
// are the only ways from a ticket to runTicket, which alone builds a describer
// that sends.

// The scopes of a run.
const (
	scopeMissing = "missing" // photos without a description
	scopePicked  = "picked"  // picked ones of those
	scopeAll     = "all"
	scopeShown   = "shown" // those the window shows or has selected
)

const (
	ticketLife = 10 * time.Minute

	// The most output tokens of a request, as in package vlm.
	describeMaxOutput = 4096
	rankMaxOutput     = 8192
	// What a request holds beside pictures and prompts: the schema and the
	// allowance for each message, rounded up.
	requestOverhead = 1600
	// The output that is expected where there is nothing to go by.
	typicalOutput         = 250
	typicalThinkingOutput = 800
	typicalRequests       = 20
	typicalWindow         = 30 * 24 * time.Hour
	photosPerGuessedGroup = 10
	// The most bytes per token of text, to estimate from the prompt.
	bytesPerToken = 4
	// The cap of a model on this computer, where the person set none: a number
	// no run reaches. Its tokens cost nothing, and a server that reports no use
	// keeps every hold in full, which would end a run for nothing.
	noTokenCap = int64(1) << 60
)

var (
	errOldEstimate  = userError("The estimate is out of date. Look at the new one")
	errChanged      = userError("The settings have changed. Look at the new estimate")
	errNothingToGo  = userError("There is no paused run to continue. Look at a new estimate")
	errCloudChanged = errors.New("the provider or the agreement changed during the run")
)

// sentFile is a photo file that a run may send, as it was when it was confirmed.
type sentFile struct {
	size, modified int64
}

func (f sentFile) unchanged(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Size() == f.size && info.ModTime().UnixNano() == f.modified
}

// sentShot is one shot: the file that stands for it, and all its photo files.
type sentShot struct {
	path  string
	files []string
}

// cloudTicket is one confirmed run. Its maps do not change once a run has it,
// except todo and ranked, which mu guards.
type cloudTicket struct {
	id, folder, scope string
	provider          storage.AIProvider // as it was at the estimate
	probe             llm.Probe
	price             llm.Price
	instructions      string
	created           time.Time

	// What may be sent: the files of the shots that were counted.
	files map[string]sentFile
	// shotOf leads from a file to the shot it may be compared in.
	shotOf map[string]string
	// copies are shots of which one file has a description and others lack it.
	copies []sentShot

	minUSD    budget.Money // the worst case of one request
	minTokens int64
	// The caps the estimate proposes. Never written again: a second start of the
	// same estimate reads them while the first one sets its caps below.
	offeredUSD    budget.Money
	offeredTokens int64
	// What the person confirmed. Written only by the one start that took the ticket.
	capUSD       budget.Money
	capTokens    int64
	forgetPeople bool

	mu     sync.Mutex
	todo   []sentShot // still without a new description
	ranked map[string]bool
}

func (t *cloudTicket) priced() bool {
	return t.price.Known && (t.price.Input > 0 || t.price.Output > 0)
}

func (t *cloudTicket) remaining() []sentShot {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.todo)
}

func (t *cloudTicket) done(path string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.todo = slices.DeleteFunc(t.todo, func(s sentShot) bool { return s.path == path })
}

// cloudRun is one part of a confirmed run: its start, or one of its continuations.
type cloudRun struct {
	ticket *cloudTicket
	first  bool
	remote *describeprovider.Remote
	budget *budget.Run
	// describeOnly: the models of this computer can't work, so this part of the
	// run scores and groups nothing.
	describeOnly bool

	// Guarded by App.cloudAI.mu.
	cancel    context.CancelFunc
	revoked   bool // stopped for good
	resumable bool // ended for a reason that can pass

	// Set by the analysis itself, which is the only one to read it.
	limitReached string // "run" or "month"

	mu  sync.Mutex
	job *jobs.Handle
}

// send makes the job say where photos go, from the first request on. It goes on
// saying so between requests, until the paid steps end: while the run waits for
// a provider that does not answer, it must not read as work on this computer.
func (r *cloudRun) send(delta int) {
	if delta <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.job.SetDestination(r.ticket.provider.Name, r.ticket.price.Source == llm.PriceLocal)
}

// paidSteps is a confirmed run as the analysis sees it.
type paidSteps struct {
	a   *App
	run *cloudRun
}

func (p paidSteps) Register(cancel context.CancelFunc) { p.a.registerCloudRun(p.run, cancel) }
func (p paidSteps) Prepare() error                     { return p.a.prepareCloudRun(p.run) }
func (p paidSteps) DescribeOnly() bool                 { return p.run.describeOnly }
func (p paidSteps) Result() *analysis.AIPaidResult     { return p.run.paidResult() }
func (p paidSteps) End(job *jobs.Handle)               { p.a.endCloudRun(p.run, job) }

func (p paidSteps) Describe(ctx context.Context, folderPath string, partOf trace.By) (int, int, analysis.MissingDescriptions, []model.Photo) {
	return p.a.runCloudSteps(ctx, folderPath, p.run, partOf)
}

func (a *App) registerCloudRun(run *cloudRun, cancel context.CancelFunc) {
	a.cloudAI.mu.Lock()
	defer a.cloudAI.mu.Unlock()
	run.cancel = cancel
	if a.cloudAI.running == nil {
		a.cloudAI.running = map[*cloudRun]struct{}{}
	}
	a.cloudAI.running[run] = struct{}{}
}

// pausing reports whether a run is ending because the person paused it.
func (a *App) pausing(run *cloudRun) bool {
	if a.appContext().Err() != nil {
		return false // quitting
	}
	a.cloudAI.mu.Lock()
	job, revoked := run.job, run.revoked
	a.cloudAI.mu.Unlock()
	return !revoked && job.Pausing()
}

// endCloudRun keeps the ticket of a run that can go on, and drops any other.
func (a *App) endCloudRun(run *cloudRun, job *jobs.Handle) {
	if run == nil {
		return
	}
	paused := job.Pausing()
	// Deferred first, so that it runs once the run is off the list: the window
	// would otherwise keep showing it as running.
	defer a.usageChanged()
	a.cloudAI.mu.Lock()
	defer a.cloudAI.mu.Unlock()
	delete(a.cloudAI.running, run)
	if run.revoked || !paused && !run.resumable {
		return
	}
	if a.cloudAI.paused == nil {
		a.cloudAI.paused = map[string]*cloudTicket{}
	}
	a.cloudAI.paused[run.ticket.folder] = run.ticket
	logger.Log.Debug("app: a paid run can be continued", "folder", run.ticket.folder)
}

// runningPaidRuns returns the ids of the runs that are under way.
func (a *App) runningPaidRuns() []string {
	a.cloudAI.mu.Lock()
	defer a.cloudAI.mu.Unlock()
	ids := make([]string, 0, len(a.cloudAI.running))
	for run := range a.cloudAI.running {
		ids = append(ids, run.ticket.id)
	}
	return ids
}

// paidRunGoing reports whether a run to a provider is under way.
func (a *App) paidRunGoing() bool {
	a.cloudAI.mu.Lock()
	defer a.cloudAI.mu.Unlock()
	return len(a.cloudAI.running) > 0
}

// stopCloudRuns ends the runs to a provider, or all for "", and drops their
// tickets.
func (a *App) stopCloudRuns(providerID string) {
	a.cloudAI.mu.Lock()
	defer a.cloudAI.mu.Unlock()
	matches := func(t *cloudTicket) bool { return providerID == "" || t.provider.ID == providerID }
	for run := range a.cloudAI.running {
		if matches(run.ticket) {
			logger.Log.Info("app: stopping a paid run", "provider", run.ticket.provider.ID)
			run.revoked = true
			run.cancel()
		}
	}
	for folder, t := range a.cloudAI.paused {
		if matches(t) {
			delete(a.cloudAI.paused, folder)
		}
	}
	if a.cloudAI.ticket != nil && matches(a.cloudAI.ticket) {
		a.cloudAI.ticket = nil
	}
}

// CloudRunEstimate is what a run would send and cost.
type CloudRunEstimate struct {
	ID         string `json:"id"` // "" if nothing can be sent
	ProviderID string `json:"providerID"`
	Provider   string `json:"provider"`
	Host       string `json:"host"`
	Model      string `json:"model"`
	Photos     int    `json:"photos"` // to describe; a RAW and its JPEG count once
	Rejected   int    `json:"rejected"`
	Videos     int    `json:"videos"`
	Groups     int    `json:"groups"` // to rank, about
	// What each scope would describe, so that the window can offer all three with
	// their numbers from one estimate.
	MissingPhotos int `json:"missingPhotos"`
	PickedPhotos  int `json:"pickedPhotos"`
	ShownPhotos   int `json:"shownPhotos"`
	AllPhotos     int `json:"allPhotos"`
	// Described have a description already, OtherModel of those by another model,
	// OtherText made with other instructions of the person.
	Described  int `json:"described"`
	OtherModel int `json:"otherModel"`
	OtherText  int `json:"otherText"`

	Priced bool `json:"priced"` // false: tokens count, not dollars
	Local  bool `json:"local"`

	ExpectedUSD     float64 `json:"expectedUSD"`
	CapUSD          float64 `json:"capUSD"`
	ExpectedTokens  int64   `json:"expectedTokens"`
	CapTokens       int64   `json:"capTokens"` // 0 for a model on this computer: no cap
	LimitUSD        float64 `json:"limitUSD"`  // of the month, 0 for none
	MonthLeftUSD    float64 `json:"monthLeftUSD"`
	SpentUSD        float64 `json:"spentUSD"`
	LimitTokens     int64   `json:"limitTokens"`
	MonthLeftTokens int64   `json:"monthLeftTokens"`
	SpentTokens     int64   `json:"spentTokens"`

	// NoModels: the models of this computer can't work, so photos get a
	// description only. Stale counts those that are left out for it: they were
	// changed since the models measured them, and only the models renew that.
	NoModels bool `json:"noModels"`
	Stale    int  `json:"stale"`

	Enough  int    `json:"enough"`  // photos that the budget allows, if fewer than Photos
	Problem string `json:"problem"` // why nothing can be sent
	// Reason is Problem for the window to act on: "noProvider", "aiOff", "key",
	// "test", "consent", "nothing", "budget".
	Reason string `json:"reason"`
}

func (e *CloudRunEstimate) refuse(reason, problem string) {
	e.ID, e.Reason, e.Problem = "", reason, problem
}

// counting is what a folder holds for a run. It makes no ticket, so that others
// than the run sheet can count without replacing one.
type counting struct {
	todo   []sentShot
	copies []sentShot
	files  map[string]sentFile
	shotOf map[string]string
	// unsent are the photos of shots that are not rejected and not part of a run
	// of picked photos.
	unsent map[string]bool

	rejected, videos, described, otherModel, otherText int
	// The photos that each scope would describe.
	missing, picked, shown, all int
	stale                       int // shots left out, see CloudRunEstimate.Stale
}

// currentDescription returns a description of the file, unless the file was
// changed since it was analysed.
func (a *App) currentDescription(path string) (*storage.VLMScoreRow, error) {
	description, err := a.store.GetVLMScore(path)
	if err != nil || description == nil || description.PromptVersion == storage.PromptToReplace {
		return nil, err
	}
	score, err := a.store.GetAIScore(path)
	if err != nil {
		return nil, err
	}
	if score != nil {
		if info, err := os.Stat(path); err != nil || analysis.FileChanged(score, info) {
			return nil, nil
		}
	}
	return description, nil
}

// rejectedShot reports whether a shot is left out: one of its files is rejected
// and none is picked.
func rejectedShot(files []string, flags map[string]storage.Flag) bool {
	has := func(flag storage.Flag) bool {
		return slices.ContainsFunc(files, func(f string) bool { return flags[f] == flag })
	}
	return !has(storage.FlagPick) && has(storage.FlagReject)
}

// folderPhotos returns the photos of a folder that the window may name.
func (a *App) folderPhotos(folder string) (paths []string, videos int, err error) {
	found, err := scanner.ScanDirectory(folder)
	if err != nil {
		return nil, 0, fmt.Errorf("read the folder: %w", err)
	}
	allowed := 0
	for i := range found {
		if a.PathAllowed == nil || !a.PathAllowed(found[i].Path) {
			continue
		}
		allowed++
		if found[i].IsVideo {
			videos++
		} else {
			paths = append(paths, found[i].Path)
		}
	}
	if len(found) > 0 && allowed == 0 {
		return nil, 0, fmt.Errorf("%s is not a folder that is open", folder)
	}
	return paths, videos, nil
}

// countCloudRun counts a folder for a run. only are the photos that the window
// shows or has selected, for scopeShown; any file of a shot stands for the shot.
func (a *App) countCloudRun(ctx context.Context, folder, scope, modelName, instructions string, only []string) (counting, error) {
	c := counting{files: map[string]sentFile{}, shotOf: map[string]string{}, unsent: map[string]bool{}}
	paths, videos, err := a.folderPhotos(folder)
	if err != nil {
		return c, err
	}
	c.videos = videos
	grouped, err := shots.Group(ctx, paths, nil, nil)
	if err != nil {
		return c, err
	}
	flags, err := a.store.FlagsOf(paths)
	if err != nil {
		return c, err
	}
	hash := vlm.HashCustomInstructions(instructions)
	// Only names photos that the folder already holds, so it opens nothing.
	named := make(map[string]bool, len(only))
	for _, path := range only {
		named[filepath.Clean(path)] = true
	}
	for _, s := range grouped {
		if err := ctx.Err(); err != nil {
			return c, err
		}
		shot := sentShot{path: s.Photo, files: s.PhotoFiles()}
		picked := slices.ContainsFunc(shot.files, func(f string) bool { return flags[f] == storage.FlagPick })
		if rejectedShot(shot.files, flags) {
			c.rejected++
			continue
		}
		if !a.analyzer.LocalScoring() {
			stale, err := a.staleShot(shot)
			if err != nil {
				return c, err
			}
			if stale {
				c.stale++
				for _, file := range shot.files {
					c.unsent[file] = true
				}
				continue
			}
		}
		var description *storage.VLMScoreRow
		lacking := 0
		for _, file := range shot.files {
			found, err := a.currentDescription(file)
			if err != nil {
				return c, err
			}
			if found == nil {
				lacking++
			} else if description == nil {
				description = found
			}
		}
		if description != nil {
			c.described++
			if description.ModelName != modelName {
				c.otherModel++
			}
			if description.CustomInstructionsHash != hash {
				c.otherText++
			}
		}
		shown := slices.ContainsFunc(shot.files, func(f string) bool { return named[f] })
		c.all++
		wanted := description == nil
		if wanted {
			score, err := a.store.GetAIScore(shot.path)
			if err != nil {
				return c, err
			}
			wanted = score == nil || score.DescribeFailures < analysis.MaxDescribeAttempts
		}
		if wanted {
			c.missing++
			if picked {
				c.picked++
			}
			if shown {
				c.shown++
			}
		}
		if scope == scopePicked && !picked || scope == scopeShown && !shown {
			for _, file := range shot.files {
				c.unsent[file] = true
			}
			continue
		}
		for _, file := range shot.files {
			info, err := os.Stat(file)
			if err != nil {
				continue
			}
			c.files[file] = sentFile{size: info.Size(), modified: info.ModTime().UnixNano()}
			c.shotOf[file] = shot.path
		}
		if description != nil && lacking > 0 && scope != scopeAll {
			c.copies = append(c.copies, shot)
		}
		if scope != scopeAll && !wanted {
			continue
		}
		c.todo = append(c.todo, shot)
	}
	return c, nil
}

// staleShot reports whether a file of a shot has results from before it was
// changed.
func (a *App) staleShot(shot sentShot) (bool, error) {
	for _, file := range shot.files {
		score, err := a.store.GetAIScore(file)
		if err != nil {
			return false, fmt.Errorf("failed to load the score of a photo: %w", err)
		}
		if score == nil {
			continue
		}
		if info, err := os.Stat(file); err == nil && analysis.StaleMeasurement(score, info) {
			return true, nil
		}
	}
	return false, nil
}

// shotsOfPerson returns the files to compare for one person: one for each shot
// that may be sent, a file in which they were found.
func shotsOfPerson(photos []string, shotOf map[string]string) []string {
	seen := map[string]int{}
	var out []string
	for _, file := range photos {
		shot, ok := shotOf[file]
		if !ok {
			continue
		}
		if i, ok := seen[shot]; ok {
			if file == shot {
				out[i] = file
			}
			continue
		}
		seen[shot] = len(out)
		out = append(out, file)
	}
	return out
}

func anyOf(photos []string, set map[string]bool) bool {
	return slices.ContainsFunc(photos, func(p string) bool { return set[p] })
}

// outsideRun returns the photos of a folder's shots that are not rejected and not
// among those that may be compared. A ranking without them would count as that of
// all of a person's photos, so such a person is left out.
func (a *App) outsideRun(ctx context.Context, folder string, comparable map[string]string) (map[string]bool, error) {
	paths, _, err := a.folderPhotos(folder)
	if err != nil {
		return nil, err
	}
	grouped, err := shots.Group(ctx, paths, nil, nil)
	if err != nil {
		return nil, err
	}
	flags, err := a.store.FlagsOf(paths)
	if err != nil {
		return nil, err
	}
	outside := map[string]bool{}
	for _, s := range grouped {
		files := s.PhotoFiles()
		if rejectedShot(files, flags) {
			continue
		}
		for _, file := range files {
			if _, ok := comparable[file]; !ok {
				outside[file] = true
			}
		}
	}
	return outside, nil
}

// countGroups is how many people a run would compare, and in how many photos on
// average.
func (a *App) countGroups(folder, scope, modelName, instructions string, c *counting, maxGroup int) (groups, photosEach int, err error) {
	scores, err := a.store.GetAIScoresForFolder(folder)
	if err != nil {
		return 0, 0, err
	}
	if len(scores) == 0 && a.analyzer.LocalScoring() {
		return len(c.todo) / photosPerGuessedGroup, min(3, maxGroup), nil
	}
	people, err := a.store.GetFaceClusters(folder)
	if err != nil {
		return 0, 0, err
	}
	photosOf, err := a.store.GetFaceClusterPhotos(folder)
	if err != nil {
		return 0, 0, err
	}
	rankings, err := a.store.GetVLMRankingsForFolder(folder)
	if err != nil {
		return 0, 0, err
	}
	hash := vlm.HashCustomInstructions(instructions)
	total := 0
	for i := range people {
		n := len(shotsOfPerson(photosOf[people[i].ID], c.shotOf))
		if n < 2 || n > maxGroup || anyOf(photosOf[people[i].ID], c.unsent) {
			continue
		}
		if scope != scopeAll && slices.ContainsFunc(rankings, func(r storage.VLMRankingGroupRow) bool {
			return analysis.RankingMatches(&r, &people[i], photosOf[people[i].ID]) && r.PromptVersion == describe.PromptVersion &&
				r.CustomInstructionsHash == hash && (len(r.Rankings) > 0 || r.ModelName == modelName)
		}) {
			continue
		}
		groups++
		total += n
	}
	if groups == 0 {
		return 0, 0, nil
	}
	return groups, (total + groups - 1) / groups, nil
}

// expectedOutput is the average output of the last 30 days for this provider and
// model, if there is enough to go by.
func (a *App) expectedOutput(p *storage.AIProvider, probe llm.Probe) (int64, error) {
	now := time.Now()
	rows, err := a.store.AIUsageRows(now.Add(-typicalWindow).Format("2006-01"), now.Format("2006-01"))
	if err != nil {
		return 0, err
	}
	var requests, output int64
	for i := range rows {
		r := &rows[i]
		if r.ProviderID == p.ID && r.Model == p.Model && r.Stage != "test" && r.UpdatedAt >= now.Add(-typicalWindow).Unix() {
			requests += r.Requests
			output += r.OutputTokens
		}
	}
	switch {
	case requests >= typicalRequests:
		return output / requests, nil
	case probe.Dialect.Effort != "" && probe.Dialect.Effort != "none":
		return typicalThinkingOutput, nil
	}
	return typicalOutput, nil
}

// promptBytes are the lengths of what is sent as text to describe one photo and
// to compare n.
func promptBytes(instructions string, n int) (description, rank int64) {
	system := len(describe.SystemPrompt(instructions))
	description = int64(system + len(describe.Stage4Prompt(describe.Stage4Input{FaceCount: 1, SharpnessScore: 0.5, SharpnessKnown: true})))
	rank = int64(system + len(describe.Stage5Prompt(describe.Stage5Input{Photos: make([]describe.Stage5Photo, n)})))
	return description, rank
}

// monthUse is what counts against the month's budget of a provider.
func (a *App) monthUse(providerID string) (budget.Usage, error) {
	return a.store.AIUsageOfMonth(providerID, time.Now().Format("2006-01"))
}

// monthLeft is what the month's budget leaves; limited is false if nothing bounds
// the money, or the tokens.
func (a *App) monthLeft(p *storage.AIProvider, price llm.Price) (cost budget.Money, tokens int64, costLimited, tokensLimited bool, err error) {
	used, err := a.monthUse(p.ID)
	if err != nil {
		return 0, 0, false, false, err
	}
	var l budget.Limits
	monthLimits(&l, p, price)
	if l.MonthCost != 0 {
		cost, costLimited = max(l.MonthCost-used.Cost, 0), true
	}
	if l.MonthTokens != 0 {
		tokens, tokensLimited = max(l.MonthTokens-used.InputTokens-used.OutputTokens, 0), true
	}
	return cost, tokens, costLimited, tokensLimited, nil
}

// EstimateCloudRun looks at a folder and says what describing it with the chosen
// provider would send and cost. Its id confirms exactly that to StartCloudRun.
// shown is read for the scope "shown" and for its count in every scope.
func (a *App) EstimateCloudRun(folder, scope string, shown []string) (_ CloudRunEstimate, err error) {
	ctx, end, err := a.begin("estimating a paid run")
	if err != nil {
		return CloudRunEstimate{}, err
	}
	defer end(&err)
	if scope != scopeMissing && scope != scopePicked && scope != scopeAll && scope != scopeShown {
		return CloudRunEstimate{}, fmt.Errorf("unknown scope %q", scope)
	}
	// An earlier sheet is gone, whatever this one can do.
	a.cloudAI.mu.Lock()
	a.cloudAI.ticket = nil
	a.cloudAI.mu.Unlock()

	var est CloudRunEstimate
	p, ok := a.activeProvider()
	if !ok {
		est.refuse("noProvider", "No AI provider is chosen")
		return est, nil
	}
	profile, err := profileOf(&p)
	if err != nil {
		return est, err
	}
	price := priceOf(&p, profile)
	est.ProviderID, est.Provider, est.Host, est.Model = p.ID, p.Name, hostOf(&p), p.Model
	est.Local = price.Source == llm.PriceLocal
	est.Priced = price.Known && (price.Input > 0 || price.Output > 0)

	probe, tested := probeOf(&p)
	state, _ := a.keyState(ctx, &p, profile.NeedsKey)
	switch {
	case !a.config().AIScoringEnabled:
		est.refuse("aiOff", "AI analysis is off. Turn it on in Settings")
	case state == "missing":
		est.refuse("key", string(errKeyMissing))
	case !tested:
		est.refuse("test", "Test the connection in Settings under AI")
	case !consented(&p):
		est.refuse("consent", "Agree to sending photos in Settings under AI")
	}
	if est.Reason != "" {
		return est, nil
	}

	folder = filepath.Clean(folder)
	instructions := vlm.SanitizeCustomInstructions(a.GetVLMCustomInstructions())
	c, err := a.countCloudRun(ctx, folder, scope, p.Model, instructions, shown)
	if err != nil {
		return est, err
	}
	groups, each, err := a.countGroups(folder, scope, p.Model, instructions, &c, profile.MaxPictures)
	if err != nil {
		return est, err
	}
	est.Photos, est.Groups = len(c.todo), groups
	est.Rejected, est.Videos, est.Described = c.rejected, c.videos, c.described
	est.NoModels, est.Stale = !a.analyzer.LocalScoring(), c.stale
	est.OtherModel, est.OtherText = c.otherModel, c.otherText
	est.MissingPhotos, est.PickedPhotos, est.AllPhotos = c.missing, c.picked, c.all
	est.ShownPhotos = c.shown

	output, err := a.expectedOutput(&p, probe)
	if err != nil {
		return est, err
	}
	photos, compared := int64(est.Photos), int64(groups)
	describeText, rankText := promptBytes(instructions, max(each, 2))
	describe := price.Of(probe.PictureTokens+describeText/bytesPerToken, output)
	rank := price.Of(int64(each)*probe.PictureTokens+rankText/bytesPerToken, 2*output)
	expectedTokens := photos*(describe.InputTokens+describe.OutputTokens) + compared*(rank.InputTokens+rank.OutputTokens)
	expectedCost := budget.Money(photos)*describe.Cost + budget.Money(compared)*rank.Cost

	// The worst case of one request, as the run will hold it.
	picture := probe.PictureTokens + (probe.PictureTokens+3)/4
	var worst budget.Amount
	if photos > 0 {
		worst = price.Of(picture+describeText+requestOverhead, describeMaxOutput)
	} else {
		_, biggest := promptBytes(instructions, profile.MaxPictures)
		worst = price.Of(int64(profile.MaxPictures)*picture+biggest+requestOverhead, rankMaxOutput)
	}
	workers := int64(max(profile.Workers, 1))
	capCost := 2*expectedCost + budget.Money(workers)*worst.Cost
	capTokens := 2*expectedTokens + workers*(worst.InputTokens+worst.OutputTokens)

	leftCost, leftTokens, costLimited, tokensLimited, err := a.monthLeft(&p, price)
	if err != nil {
		return est, err
	}
	used, err := a.monthUse(p.ID)
	if err != nil {
		return est, err
	}
	est.SpentUSD, est.SpentTokens = usd(used.Cost), used.InputTokens+used.OutputTokens
	if costLimited {
		est.LimitUSD, est.MonthLeftUSD = usd(p.LimitCost), usd(leftCost)
		capCost = min(capCost, leftCost)
		if expectedCost > leftCost && describe.Cost > 0 {
			est.Enough = int(min(int64(leftCost/describe.Cost), photos))
		}
	}
	if tokensLimited {
		est.LimitTokens, est.MonthLeftTokens = p.LimitTokens, leftTokens
		capTokens = min(capTokens, leftTokens)
		if expectedTokens > leftTokens {
			est.Enough = int(min(leftTokens/(describe.InputTokens+describe.OutputTokens), photos))
		}
	}
	est.ExpectedUSD, est.ExpectedTokens = usd(expectedCost), expectedTokens
	est.CapUSD, est.CapTokens = usd(capCost), capTokens
	if est.Local {
		est.CapTokens, capTokens = 0, noTokenCap
	}

	switch {
	case photos == 0 && groups == 0:
		est.refuse("nothing", "All photos have a description")
		return est, nil
	case costLimited && leftCost < worst.Cost, tokensLimited && leftTokens < worst.InputTokens+worst.OutputTokens:
		est.refuse("budget", "This month's budget is used up")
		return est, nil
	}

	id, err := randomID()
	if err != nil {
		return est, err
	}
	ticket := &cloudTicket{
		id: id, folder: folder, scope: scope, provider: p, probe: probe, price: price,
		instructions: instructions, created: time.Now(),
		files: c.files, shotOf: c.shotOf, copies: c.copies, todo: c.todo, ranked: map[string]bool{},
		minUSD: worst.Cost, offeredUSD: capCost,
		minTokens: worst.InputTokens + worst.OutputTokens, offeredTokens: capTokens,
	}
	a.cloudAI.mu.Lock()
	a.cloudAI.ticket = ticket
	a.cloudAI.mu.Unlock()
	est.ID = id
	logger.Log.Debug("app: paid run estimated", "folder", folder, "scope", scope,
		"photos", est.Photos, "groups", groups, "provider", p.ID)
	return est, nil
}

// unchanged says whether everything about the provider is still as confirmed.
func (a *App) unchanged(t *cloudTicket) error {
	p, err := a.store.GetAIProvider(t.provider.ID)
	if errors.Is(err, storage.ErrAIProviderNotFound) {
		return errChanged
	}
	if err != nil {
		return err
	}
	if p.Revision != t.provider.Revision || a.config().AIProvider != p.ID || !consented(&p) ||
		vlm.SanitizeCustomInstructions(a.GetVLMCustomInstructions()) != t.instructions {
		return errChanged
	}
	return nil
}

// CloudRunOptions are what the person set in the run sheet.
type CloudRunOptions struct {
	ForgetPeople bool    `json:"forgetPeople"`
	CapUSD       float64 `json:"capUSD"` // 0 takes the estimate's cap
	CapTokens    int64   `json:"capTokens"`
}

// chooseCaps returns the caps of a run: the person's, else the estimate's. It
// leaves the ticket as it is, so that a refused number can be corrected.
func (a *App) chooseCaps(t *cloudTicket, opts CloudRunOptions) (capUSD budget.Money, capTokens int64, err error) {
	capUSD, capTokens = t.offeredUSD, t.offeredTokens
	if math.IsNaN(opts.CapUSD) || math.IsInf(opts.CapUSD, 0) || opts.CapUSD < 0 || opts.CapUSD > 1e6 || opts.CapTokens < 0 {
		return 0, 0, userError("The limit of this run must be an amount above 0")
	}
	leftCost, leftTokens, costLimited, tokensLimited, err := a.monthLeft(&t.provider, t.price)
	if err != nil {
		return 0, 0, err
	}
	if t.priced() {
		chosen := budget.Money(math.Round(opts.CapUSD * float64(budget.USD)))
		switch {
		case opts.CapUSD == 0:
			if costLimited {
				capUSD = min(capUSD, leftCost)
			}
		case costLimited && chosen > leftCost:
			return 0, 0, userError(fmt.Sprintf("This month's budget has $%.2f left", usd(leftCost)))
		default:
			capUSD = chosen
		}
		if capUSD < t.minUSD {
			return 0, 0, userError(fmt.Sprintf("The limit of this run must be at least $%.4f, the most that one request can cost", usd(t.minUSD)))
		}
		capTokens = opts.CapTokens // none unless chosen
		if capTokens > 0 && capTokens < t.minTokens {
			return 0, 0, userError(fmt.Sprintf("The limit of this run must be at least %d tokens", t.minTokens))
		}
		return capUSD, capTokens, nil
	}
	switch {
	case opts.CapTokens == 0:
		if tokensLimited {
			capTokens = min(capTokens, leftTokens)
		}
	case tokensLimited && opts.CapTokens > leftTokens:
		return 0, 0, userError(fmt.Sprintf("This month's budget has %d tokens left", leftTokens))
	default:
		capTokens = opts.CapTokens
	}
	if capTokens < t.minTokens {
		return 0, 0, userError(fmt.Sprintf("The limit of this run must be at least %d tokens", t.minTokens))
	}
	return 0, capTokens, nil
}

// StartCloudRun runs the estimate with that id: an id starts one run, within ten
// minutes, and only while nothing about the provider has changed.
func (a *App) StartCloudRun(id string, opts CloudRunOptions) (err error) {
	ctx, end, err := a.begin("starting a paid run")
	if err != nil {
		return err
	}
	defer end(&err)

	a.cloudAI.mu.Lock()
	ticket := a.cloudAI.ticket
	a.cloudAI.mu.Unlock()
	if ticket == nil || id == "" || ticket.id != id || time.Since(ticket.created) > ticketLife {
		return errOldEstimate
	}
	if err := a.unchanged(ticket); err != nil {
		return err
	}
	capUSD, capTokens, err := a.chooseCaps(ticket, opts)
	if err != nil {
		return err // the ticket stays: the person corrects the number
	}
	// It works once: of two calls, one takes it.
	a.cloudAI.mu.Lock()
	taken := a.cloudAI.ticket != ticket
	if !taken {
		a.cloudAI.ticket = nil
	}
	a.cloudAI.mu.Unlock()
	if taken {
		return errOldEstimate
	}
	ticket.capUSD, ticket.capTokens, ticket.forgetPeople = capUSD, capTokens, opts.ForgetPeople
	if err := a.runTicket(ctx, ticket, true); err != nil {
		return err
	}
	a.paidRunForRequest(ticket.folder)
	return nil
}

// runLeft is what a ticket may still spend. The ledger holds it: the parts of a
// run share its id.
func (a *App) runLeft(t *cloudTicket) (cost budget.Money, tokens int64, err error) {
	rows, err := a.store.AIUsageRows(t.created.Format("2006-01"), time.Now().Format("2006-01"))
	if err != nil {
		return 0, 0, err
	}
	cost, tokens = t.capUSD, t.capTokens
	for i := range rows {
		if rows[i].RunID == t.id {
			cost -= rows[i].Cost + rows[i].ReservedCost
			tokens -= rows[i].InputTokens + rows[i].OutputTokens + rows[i].ReservedTokens
		}
	}
	return max(cost, 0), max(tokens, 0), nil
}

// canContinue says whether a paused run can go on as confirmed.
func (a *App) canContinue(t *cloudTicket) (cost budget.Money, tokens int64, err error) {
	if err := a.unchanged(t); err != nil {
		return 0, 0, err
	}
	for _, shot := range t.remaining() {
		if file, ok := t.files[shot.path]; !ok || !file.unchanged(shot.path) {
			return 0, 0, userError("A photo of this run was changed or removed. Look at a new estimate")
		}
	}
	if cost, tokens, err = a.runLeft(t); err != nil {
		return 0, 0, err
	}
	leftCost, leftTokens, costLimited, tokensLimited, err := a.monthLeft(&t.provider, t.price)
	if err != nil {
		return 0, 0, err
	}
	// The month's use holds this run's, so what is left must cover the run's rest.
	spent := t.priced() && (cost < t.minUSD || costLimited && leftCost < cost)
	if t.capTokens > 0 {
		spent = spent || tokens < t.minTokens || tokensLimited && leftTokens < tokens
	}
	if spent {
		return 0, 0, userError("What was confirmed for this run is used up. Look at a new estimate")
	}
	return cost, tokens, nil
}

// PausedCloudRun tells what continuing a run may still spend.
type PausedCloudRun struct {
	CanContinue bool    `json:"canContinue"`
	Priced      bool    `json:"priced"`
	LeftUSD     float64 `json:"leftUSD"`
	LeftTokens  int64   `json:"leftTokens"` // 0 where no number of tokens bounds the run
	Photos      int     `json:"photos"`
	Reason      string  `json:"reason"` // why it can't continue
}

func (a *App) pausedTicket(folder string) *cloudTicket {
	a.cloudAI.mu.Lock()
	defer a.cloudAI.mu.Unlock()
	return a.cloudAI.paused[filepath.Clean(folder)]
}

// PausedCloudRun says whether the paused run of a folder can be continued, or
// needs a new estimate.
func (a *App) PausedCloudRun(folder string) (_ PausedCloudRun, err error) {
	_, end, err := a.begin("looking at a paused run")
	if err != nil {
		return PausedCloudRun{}, err
	}
	defer end(&err)
	ticket := a.pausedTicket(folder)
	if ticket == nil {
		return PausedCloudRun{Reason: string(errNothingToGo)}, nil
	}
	cost, tokens, err := a.canContinue(ticket)
	var shown userError
	if errors.As(err, &shown) {
		return PausedCloudRun{Reason: string(shown)}, nil
	}
	if err != nil {
		return PausedCloudRun{}, err
	}
	if ticket.capTokens == noTokenCap {
		tokens = 0
	}
	return PausedCloudRun{
		CanContinue: true, Priced: ticket.priced(), LeftUSD: usd(cost), LeftTokens: tokens,
		Photos: len(ticket.remaining()),
	}, nil
}

// ContinueCloudRun goes on with the photos of a paused run that are still open,
// under what was confirmed for it.
func (a *App) ContinueCloudRun(folder string) (err error) {
	ctx, end, err := a.begin("continuing a paid run")
	if err != nil {
		return err
	}
	defer end(&err)
	a.cloudAI.mu.Lock()
	ticket := a.cloudAI.paused[filepath.Clean(folder)]
	delete(a.cloudAI.paused, filepath.Clean(folder)) // one Continue at a time
	a.cloudAI.mu.Unlock()
	if ticket == nil {
		return errNothingToGo
	}
	if _, _, err := a.canContinue(ticket); err != nil {
		return err
	}
	return a.runTicket(ctx, ticket, false)
}

// runTicket starts the analysis of a ticket's folder with a describer that sends.
// Nothing else builds one. Each part of a run has its own.
func (a *App) runTicket(ctx context.Context, t *cloudTicket, first bool) (err error) {
	localReady := a.analyzer.LocalScoring()
	if err := a.analyzer.Preflight(a.config().AIScoringEnabled, true); err != nil {
		return userError(err.Error())
	}
	if a.thumbCache == nil {
		return errors.New("the photos can't be read: there is no thumbnail cache")
	}
	// A failure from here on can pass, and the run was confirmed.
	defer func() {
		if err != nil && !first {
			a.cloudAI.mu.Lock()
			defer a.cloudAI.mu.Unlock()
			a.cloudAI.paused[t.folder] = t
		}
	}()

	endpoint, err := a.endpoint(ctx, &t.provider)
	if err != nil {
		return err
	}
	if err := a.checkRunsHere(ctx, endpoint, &t.provider, t.provider.Model); err != nil {
		return err
	}
	asked, err := a.providerFor(endpoint)
	if err != nil {
		return fmt.Errorf("failed to reach the provider: %w", err)
	}
	spending, err := budget.NewRun(a.ledger(),
		budget.Entry{RunID: t.id, ProviderID: t.provider.ID, ProviderName: t.provider.Name, Model: t.provider.Model},
		t.price.Price, a.runLimits(t))
	if err != nil {
		return fmt.Errorf("failed to start counting: %w", err)
	}
	newGate := llm.NewGate
	if a.cloudAI.newGate != nil {
		newGate = a.cloudAI.newGate
	}
	run := &cloudRun{ticket: t, first: first, budget: spending, describeOnly: !localReady}
	run.remote, err = describeprovider.NewRemote(describeprovider.RemoteConfig{
		Provider: asked,
		Probe:    t.probe,
		Load:     a.thumbCache.LoadForAnalysis,
		Run:      spending,
		Gate:     newGate(max(endpoint.Profile.Workers, 1)),
		Price:    t.price.Price,
		Profile:  t.provider.Profile,
		Name:     t.provider.Name,
		Sending:  run.send,
		// A pause lets what is out finish. Stopping, quitting and a withdrawn
		// agreement do not.
		Finishing: func() bool { return a.pausing(run) },
	})
	if err != nil {
		return err
	}

	a.cloudAI.mu.Lock()
	delete(a.cloudAI.paused, t.folder) // a new run replaces a paused one
	a.cloudAI.mu.Unlock()
	return a.analyzer.Begin(t.folder, paidSteps{a, run})
}

// runLimits is asked before every request: the month's budget as it is now, and
// an end to the run once the provider or the agreement is another.
func (a *App) runLimits(t *cloudTicket) func() (budget.Limits, error) {
	return func() (budget.Limits, error) {
		p, err := a.store.GetAIProvider(t.provider.ID)
		if errors.Is(err, storage.ErrAIProviderNotFound) {
			return budget.Limits{}, errCloudChanged
		}
		if err != nil {
			return budget.Limits{}, err
		}
		if p.BaseURL != t.provider.BaseURL || p.Model != t.provider.Model || !consented(&p) || a.config().AIProvider != p.ID {
			return budget.Limits{}, errCloudChanged
		}
		l := budget.Limits{RunCost: t.capUSD, RunTokens: t.capTokens}
		monthLimits(&l, &p, t.price)
		return l, nil
	}
}

// prepareCloudRun marks, before a new run, what it replaces. Descriptions stay
// until their replacement has arrived. Where the models of this computer can't
// work, scores stay: nothing could make them again. People are still forgotten
// when that was asked for, because face data goes when the person says so.
func (a *App) prepareCloudRun(run *cloudRun) error {
	t := run.ticket
	if !run.first || !t.forgetPeople && t.scope != scopeAll {
		return nil
	}
	if t.scope == scopeAll {
		// So that a stopped run still counts what it has not replaced as to be
		// described, and nobody pays again for what it has.
		var files []string
		for _, shot := range t.remaining() {
			files = append(files, shot.files...)
		}
		if err := a.store.MarkDescriptionsToReplace(t.folder, files); err != nil {
			return err
		}
	}
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	if t.forgetPeople {
		if err := a.store.DeleteFacesForFolder(by, t.folder); err != nil {
			return err
		}
	}
	if run.describeOnly {
		if !t.forgetPeople {
			return nil
		}
		a.analysis.RemoveOutdatedRankings(by, t.folder)
		return a.analyzer.ClearFacePictures()
	}
	// Without their faces, photos have to be scored again as well.
	if err := a.store.MarkAIScoresOutdated(t.folder); err != nil {
		return err
	}
	if err := a.analyzer.ForgetMissing(by, t.folder); err != nil {
		return err
	}
	return a.analyzer.ClearFacePictures()
}

// copyDescription gives the other files of a shot the description of one, which
// stays by whoever made it.
func (a *App) copyDescription(by trace.By, folderPath string, row storage.VLMScoreRow, files []string, describeOnly bool) {
	for _, file := range files {
		if file == row.PhotoPath {
			continue
		}
		if describeOnly {
			if err := a.analyzer.EnsureScoreRow(by, file); err != nil {
				logger.Log.Warn("app: a description is not copied", "path", file, "error", err)
				continue
			}
		}
		copied, from := row, row.PhotoPath
		copied.PhotoPath, copied.FolderPath = file, folderPath
		if err := a.store.CopyVLMScore(by, from, copied); err != nil {
			logger.Log.Warn("app: failed to copy a description", "path", file, "error", err)
			continue
		}
		a.descriptions.EmitDescribed(copied)
	}
}

// sendable returns the shots of a run that still are as confirmed, and need what
// they would be sent for.
func (a *App) sendable(run *cloudRun) (photos []model.Photo, shotFiles map[string][]string) {
	t := run.ticket
	shotFiles = map[string][]string{}
	todo := t.remaining()
	paths := make([]string, 0, len(t.files))
	for path := range t.files {
		paths = append(paths, path)
	}
	flags, err := a.store.FlagsOf(paths)
	if err != nil {
		logger.Log.Warn("app: the flags can't be read, so nothing is sent", "error", err)
		return nil, shotFiles
	}
	var upkeep trace.By
	if run.describeOnly {
		if upkeep, err = a.store.CullSnap(); err != nil {
			logger.Log.Warn("app: nothing can be recorded, so nothing is sent", "error", err)
			return nil, shotFiles
		}
	}
	for _, shot := range todo {
		file, ok := t.files[shot.path]
		if rejectedShot(shot.files, flags) || !ok || !file.unchanged(shot.path) {
			t.done(shot.path)
			continue
		}
		if t.scope != scopeAll {
			if found, err := a.currentDescription(shot.path); err == nil && found != nil {
				t.done(shot.path) // another run described it meanwhile
				continue
			}
		}
		if run.describeOnly {
			if err := a.analyzer.EnsureScoreRow(upkeep, shot.path); err != nil {
				logger.Log.Warn("app: a photo is not sent", "path", shot.path, "error", err)
				continue
			}
		}
		// A photo that could not be analysed here waits for the next run.
		if score, err := a.store.GetAIScore(shot.path); err != nil || score == nil {
			continue
		}
		photos = append(photos, model.Photo{Path: shot.path})
		shotFiles[shot.path] = shot.files
	}
	return photos, shotFiles
}

// cloudDescribing describes with the run's provider: several photos at once,
// from the originals.
func (a *App) cloudDescribing(ctx context.Context, run *cloudRun, photos []model.Photo, shotFiles map[string][]string) *analysis.Describing {
	t := run.ticket
	profile, _ := profileOf(&t.provider) // runTicket has built from it
	comparable := map[string]string{}
	paths := make([]string, 0, len(t.shotOf))
	for path := range t.shotOf {
		paths = append(paths, path)
	}
	flags, err := a.store.FlagsOf(paths)
	if err != nil {
		logger.Log.Warn("app: the flags can't be read, so no photos are compared", "error", err)
	} else {
		// Rejected or changed since the estimate: not compared.
		filesOf := map[string][]string{}
		for path, shot := range t.shotOf {
			filesOf[shot] = append(filesOf[shot], path)
		}
		for path, shot := range t.shotOf {
			if !rejectedShot(filesOf[shot], flags) && t.files[path].unchanged(path) {
				comparable[path] = shot
			}
		}
	}
	// Only people whose photos are all in the run are compared, whatever the scope:
	// the run may hold the picked photos only, or lack one added after the estimate.
	outside, err := a.outsideRun(ctx, t.folder, comparable)
	if err != nil {
		logger.Log.Warn("app: the folder can't be read, so no photos are compared", "error", err)
		comparable = nil
	}
	return &analysis.Describing{
		By:           run.remote,
		Source:       providerMaker(t, profile),
		LedgerRun:    t.id,
		Photos:       photos,
		Workers:      max(profile.Workers, 1),
		MaxGroup:     profile.MaxPictures,
		Instructions: t.instructions,
		Picture:      func(path string) (string, error) { return path, nil },
		InferScore:   run.remote.ScorePhoto,
		InferRank:    run.remote.RankPhotos,
		Classify:     classifyRemote,
		Saved: func(by trace.By, folderPath string, row storage.VLMScoreRow) {
			a.copyDescription(by, folderPath, row, shotFiles[row.PhotoPath], run.describeOnly)
			t.done(row.PhotoPath)
		},
		Group: func(_ storage.FaceCluster, photos []string) ([]string, bool) {
			group := shotsOfPerson(photos, comparable)
			return group, len(group) >= 2 && len(group) <= profile.MaxPictures && !anyOf(photos, outside)
		},
		Cached: t.scope != scopeAll,
		Ranked: func(label string) {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.ranked[label] = true
		},
		SkipRank: func(label string) bool {
			t.mu.Lock()
			defer t.mu.Unlock()
			return t.ranked[label]
		},
		Refused: func(err error) bool {
			var stop *describeprovider.StopError
			return errors.As(err, &stop) && stop.Reason == describeprovider.StopReason(llm.StopRefused)
		},
	}
}

// classifyRemote says what a failed request to a provider means. A network, key,
// credit or limit problem says nothing about the photo.
func classifyRemote(err error) analysis.FailureKind {
	var stop *describeprovider.StopError
	if errors.As(err, &stop) {
		return analysis.FailStop
	}
	if errors.Is(err, describeprovider.ErrRefused) || errors.Is(err, describeprovider.ErrUnreadable) {
		return analysis.FailPhoto
	}
	var failed *llm.Error
	if errors.As(err, &failed) {
		switch failed.Kind {
		case llm.TooLarge:
			return analysis.FailPhoto
		case llm.BadRequest:
			return analysis.FailSuspect
		}
	}
	return analysis.FailSkip
}

// runCloudSteps describes and ranks the photos of a confirmed run. It returns how
// many got a description, what is left and the photos that were to be described.
func (a *App) runCloudSteps(ctx context.Context, folderPath string, run *cloudRun, partOf trace.By) (described, compared int, missing analysis.MissingDescriptions, photos []model.Photo) {
	t := run.ticket
	run.mu.Lock()
	run.job = analysis.JobOf(ctx)
	run.mu.Unlock()
	defer run.job.SetDestination("", false)

	copier, err := a.store.CullSnap()
	if err != nil {
		logger.Log.Warn("app: descriptions are not copied to the other file of a shot", "error", err)
	}
	for _, shot := range t.copies {
		for _, file := range shot.files {
			if row, err := a.currentDescription(file); err == nil && row != nil {
				a.copyDescription(copier, folderPath, *row, slices.DeleteFunc(slices.Clone(shot.files), func(f string) bool {
					found, err := a.currentDescription(f)
					return err == nil && found != nil
				}), run.describeOnly)
				break
			}
		}
	}

	photos, shotFiles := a.sendable(run)
	d := a.cloudDescribing(ctx, run, photos, shotFiles)
	d.PartOf = partOf
	var out analysis.DescribeOutcome
	if len(photos) > 0 && ctx.Err() == nil {
		a.progress().Step(ctx, "ai:step-started", analysis.AIStepEvent{Step: "describe", Total: len(photos)})
		out = a.descriptions.Describe(ctx, folderPath, d)
		a.descriptions.RecordFailures(out.Failed)
		switch {
		case ctx.Err() != nil:
		case out.Stop != nil:
			a.stopCloudStep(ctx, "describe", run, out.Stop)
		case out.Unsaved > 0:
			a.progress().StepFailed(ctx, "describe", fmt.Sprintf("%s could not describe %d of %d photos. The log has the details",
				t.provider.Name, out.Unsaved, len(photos)))
		default:
			a.progress().Step(ctx, "ai:step-completed", analysis.AIStepEvent{Step: "describe", Total: len(photos)})
		}
	}

	if out.Stop == nil && ctx.Err() == nil {
		clusters, err := a.store.GetFaceClusters(folderPath)
		if err != nil {
			logger.Log.Warn("app: failed to load people to compare", "error", err)
		}
		if len(clusters) > 0 {
			a.progress().Step(ctx, "ai:step-started", analysis.AIStepEvent{Step: "rank", Total: len(clusters)})
			ranked := a.descriptions.Rank(ctx, folderPath, clusters, d)
			compared = ranked.People
			switch {
			case ctx.Err() != nil:
			case ranked.Stop != nil:
				a.stopCloudStep(ctx, "rank", run, ranked.Stop)
			case ranked.Failed > 0:
				a.progress().StepFailed(ctx, "rank", fmt.Sprintf("%s could not compare the photos of %d people. The log has the details",
					t.provider.Name, ranked.Failed))
			default:
				a.progress().Step(ctx, "ai:step-completed", analysis.AIStepEvent{Step: "rank", Total: len(clusters)})
			}
		}
	}

	for _, shot := range t.remaining() {
		score, err := a.store.GetAIScore(shot.path)
		switch {
		case err != nil || score == nil:
		case score.DescribeFailures < analysis.MaxDescribeAttempts:
			missing.Retry++
		default:
			missing.GivenUp++
		}
	}
	spent := run.budget.Spent()
	logger.Log.Info("app: paid steps ended", "provider", t.provider.ID, "described", out.Described,
		"left", missing.Retry, "inputTokens", spent.InputTokens, "outputTokens", spent.OutputTokens,
		"cost", int64(spent.Cost))
	return out.Described, compared, missing, photos
}

// paidResult is what a part of a paid run used, for the window to say at its end.
func (r *cloudRun) paidResult() *analysis.AIPaidResult {
	spent := r.budget.Spent()
	return &analysis.AIPaidResult{
		Priced: r.ticket.priced(), SpentUSD: usd(spent.Cost), SpentTokens: spent.InputTokens + spent.OutputTokens,
		Limit: r.limitReached, Left: len(r.ticket.remaining()),
	}
}

// stopCloudStep tells why the provider's part of a run ended early, and keeps the
// run for Continue if the reason can pass.
func (a *App) stopCloudStep(ctx context.Context, step string, run *cloudRun, err error) {
	message, resumable := stopMessage(err, run.ticket, len(run.ticket.remaining()))
	var stop *describeprovider.StopError
	if errors.As(err, &stop) && stop.Reason == describeprovider.StopLimit {
		run.limitReached = "run"
		var limit *budget.LimitError
		if errors.As(err, &limit) && limit.Scope == budget.ScopeMonth {
			run.limitReached = "month"
		}
	}
	a.cloudAI.mu.Lock()
	run.resumable = resumable
	a.cloudAI.mu.Unlock()
	a.progress().StepFailed(ctx, step, message)
}

// stopMessage words why a run stopped. It holds nothing that the provider said.
func stopMessage(err error, t *cloudTicket, left int) (message string, resumable bool) {
	const saved = " Descriptions made so far are saved."
	name, model := t.provider.Name, t.provider.Model
	var stop *describeprovider.StopError
	if !errors.As(err, &stop) {
		return name + " could not be asked." + saved, false
	}
	switch stop.Reason {
	case describeprovider.StopReason(llm.StopAuth):
		return name + " refused the key. Check it in Settings under AI.", false
	case describeprovider.StopReason(llm.StopNoCredit):
		return "Your " + name + " account has no credit left." + saved + " Add credit at " + name + ", then analyze again.", false
	case describeprovider.StopReason(llm.StopNoModel):
		return name + " no longer offers " + model + " to your account. Choose another model in Settings.", false
	case describeprovider.StopReason(llm.StopRedirect):
		return "This address sends requests elsewhere, so CullSnap stopped. Check it in Settings.", false
	case describeprovider.StopReason(llm.StopLongWait):
		var wait *llm.StopError
		minutes := 5
		if errors.As(err, &wait) {
			minutes = int(math.Ceil(wait.Wait.Minutes()))
		}
		return fmt.Sprintf("%s asks to wait %d minutes. Continue later in Activity.", name, minutes), true
	case describeprovider.StopReason(llm.StopGivingUp):
		return name + " is not answering." + saved + " Continue later in Activity.", true
	case describeprovider.StopReason(llm.StopNotAccepting), describeprovider.StopReason(llm.StopNoAnswer):
		return name + " is not accepting requests now." + saved + " Continue later in Activity.", true
	case describeprovider.StopReason(llm.StopRefused):
		return name + " no longer accepts CullSnap's requests for " + model + ". Test the connection again in Settings under AI.", false
	case describeprovider.StopUnreadable:
		return model + " gave answers that CullSnap can't use. Try another model.", false
	case describeprovider.StopLimit:
		rest := "Not all photos were compared."
		if left > 0 {
			rest = fmt.Sprintf("%d photos are left.", left)
		}
		var limit *budget.LimitError
		if errors.As(err, &limit) && limit.Scope == budget.ScopeMonth {
			return "This month's budget is reached. " + rest + " Raise it in Settings under AI, or wait for next month.", false
		}
		return "This run's limit is reached. " + rest + " Analyze again to go on.", false
	}
	if errors.Is(err, errCloudChanged) {
		return "The settings of " + name + " changed, so CullSnap stopped sending.", false
	}
	return "CullSnap could not record the spending, so it stopped sending.", false
}
