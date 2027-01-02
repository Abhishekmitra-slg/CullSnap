package analysis

import (
	"context"
	"cullsnap/internal/describe"
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
)

// OwnMaker is CullSnap working with a model on this computer.
func OwnMaker(model string) trace.Source {
	return trace.Source{Kind: trace.KindOwn, Name: "CullSnap", Model: model}
}

// localMaker is who describes with the engine on this computer.
func localMaker(info describe.ModelInfo) trace.Source {
	return OwnMaker(info.Name)
}

// Recorder is what the database needs to say who made a result.
type Recorder interface {
	StartRun(run trace.NewRun) (trace.By, error)
	EndRun(by trace.By, outcome trace.Outcome, photos int) error
}

// StartRun records that a step of an analysis begins. Nothing is analyzed
// without it, because its results could not be saved.
func StartRun(store Recorder, kind trace.RunKind, source trace.Source, folder, ledgerRun string, partOf trace.By) (trace.By, error) {
	return store.StartRun(trace.NewRun{
		Source: source, Kind: kind, Dir: folder, PartOf: partOf.Run(), LedgerRun: ledgerRun,
	})
}

// EndRun records how a step ended. The results are stored by then, so a failure
// is only logged: the run then reads as one that did not finish.
func EndRun(ctx context.Context, store Recorder, by trace.By, outcome trace.Outcome, photos int) {
	if ctx.Err() != nil {
		outcome = trace.OutcomeStopped
	}
	if err := store.EndRun(by, outcome, photos); err != nil {
		logger.Log.Warn("analysis: the end of a run is not recorded", "run", by.Run(), "error", err)
	}
}
