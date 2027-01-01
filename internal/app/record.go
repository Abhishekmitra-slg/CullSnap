package app

import (
	"context"
	"cullsnap/internal/llm"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/vlm"
)

// ownMaker is CullSnap working with a model on this computer.
func ownMaker(model string) trace.Source {
	return trace.Source{Kind: trace.KindOwn, Name: "CullSnap", Model: model}
}

// providerMaker is the provider of a paid run, as it was at the estimate. The
// company that gets the photos is not named for a model on the person's own
// computer or network, nor for an address that they typed in themselves.
func providerMaker(t *cloudTicket, profile llm.Profile) trace.Source {
	source := trace.Source{Kind: trace.KindProvider, Ref: t.provider.ID, Name: t.provider.Name, Model: t.provider.Model}
	if !profile.BaseURLFixed || addressOf(&t.provider, profile).Local() {
		return source
	}
	source.SendsTo = profile.Name
	return source
}

// localMaker is who describes with the engine on this computer.
func localMaker(info vlm.ModelInfo) trace.Source {
	return ownMaker(info.Name)
}

// startRun records that a step of an analysis begins. Nothing is analysed
// without it, because its results could not be saved.
func (a *App) startRun(kind trace.RunKind, source trace.Source, folder, ledgerRun string, partOf trace.By) (trace.By, error) {
	return a.store.StartRun(trace.NewRun{
		Source: source, Kind: kind, Dir: folder, PartOf: partOf.Run(), LedgerRun: ledgerRun,
	})
}

// endRun records how a step ended. The results are stored by then, so a failure
// is only logged: the run then reads as one that did not finish.
func (a *App) endRun(ctx context.Context, by trace.By, outcome trace.Outcome, photos int) {
	if ctx.Err() != nil {
		outcome = trace.OutcomeStopped
	}
	if err := a.store.EndRun(by, outcome, photos); err != nil {
		logger.Log.Warn("app: the end of a run is not recorded", "run", by.Run(), "error", err)
	}
}

// endMove takes a move out of the journal and records how it ended, as the
// person's doing.
func (a *App) endMove(id int64, end storage.MoveEnd, at string) error {
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	return a.store.EndMove(by, id, end, at)
}

// clearMarks drops the marks of a photo that is gone.
func (a *App) clearMarks(path string, batchID int64) error {
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	return a.store.ClearMarks(by, path, batchID)
}
