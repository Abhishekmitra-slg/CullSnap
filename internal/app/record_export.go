package app

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// exportPage is how many lines of the record are read at a time.
const exportPage = 5000

// ExportAIRecord asks where to, and writes the record of who did what as a CSV
// file there. It returns the path of the file, or "" when the person cancels.
func (a *App) ExportAIRecord() (_ string, err error) {
	ctx, end, err := a.begin("export of the record of AI")
	if err != nil {
		return "", err
	}
	defer end(&err)

	path, err := wailsRuntime.SaveFileDialog(a.appContext(), wailsRuntime.SaveDialogOptions{
		Title:           "Save the record of AI use",
		DefaultFilename: "cullsnap-ai-record.csv",
		Filters:         []wailsRuntime.FileFilter{{DisplayName: "CSV (*.csv)", Pattern: "*.csv"}},
	})
	if err != nil {
		return "", fmt.Errorf("failed to open the save dialog: %w", err)
	}
	if path == "" {
		return "", nil
	}
	if err := a.writeAIRecord(ctx, path); err != nil {
		return "", err
	}
	return path, nil
}

// writeAIRecord writes the record to path, which is replaced only by a whole file.
func (a *App) writeAIRecord(ctx context.Context, path string) (err error) {
	// The dialog lets any file be chosen, photos among them.
	if !strings.EqualFold(filepath.Ext(path), ".csv") {
		return userError("Give the file a name that ends in .csv")
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".cullsnap-record-*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create the file: %w", err)
	}
	defer func() {
		if err == nil {
			return
		}
		_ = file.Close() //nolint:errcheck // closed already unless writing failed
		if errRemove := os.Remove(file.Name()); errRemove != nil && !errors.Is(errRemove, os.ErrNotExist) {
			logger.Log.Warn("app: a half written record is left", "path", file.Name(), "error", errRemove)
		}
	}()
	lines, err := a.writeRecordLines(ctx, file)
	if err != nil {
		return err
	}
	// Without this, a crash soon after could leave an empty file in the place
	// of the one it replaced.
	if err := file.Sync(); err != nil {
		return fmt.Errorf("failed to write the file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("failed to write the file: %w", err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("failed to put the file in place: %w", err)
	}
	logger.Log.Info("app: the record of AI was exported", "lines", lines)
	return nil
}

func (a *App) writeRecordLines(ctx context.Context, to io.Writer) (int, error) {
	out := csv.NewWriter(to)
	header := []string{
		"time_utc", "photo", "folder", "action", "value", "was", "was_by", "was_name", "was_model",
		"by", "name", "model", "sends_to",
	}
	if err := out.Write(header); err != nil {
		return 0, fmt.Errorf("failed to write the file: %w", err)
	}
	count, after := 0, int64(0)
	for {
		if err := ctx.Err(); err != nil {
			return 0, fmt.Errorf("the export was interrupted: %w", err)
		}
		rows, err := a.store.RecordRows(after, exportPage)
		if err != nil {
			return 0, err
		}
		for i := range rows {
			if err := out.Write(recordCells(&rows[i])); err != nil {
				return 0, fmt.Errorf("failed to write the file: %w", err)
			}
		}
		count += len(rows)
		if len(rows) < exportPage {
			break
		}
		after = rows[len(rows)-1].ID
	}
	out.Flush()
	if err := out.Error(); err != nil {
		return 0, fmt.Errorf("failed to write the file: %w", err)
	}
	return count, nil
}

func recordCells(row *storage.RecordRow) []string {
	// A mark without a recorded maker is not the person's.
	maker := func(source trace.Source) string {
		if source.Kind == "" {
			return "not recorded"
		}
		return string(source.Kind)
	}
	wasBy := ""
	if row.Was != "" {
		wasBy = maker(row.WasBy)
	}
	cells := []string{
		time.UnixMilli(row.At).UTC().Format("2006-01-02T15:04:05.000Z"),
		row.Path, row.Folder, row.Action, row.Value, row.Was, wasBy, row.WasBy.Name, row.WasBy.Model,
		maker(row.By), row.By.Name, row.By.Model, row.By.SendsTo,
	}
	for i := range cells {
		cells[i] = plainCell(cells[i])
	}
	return cells
}

// plainCell keeps a spreadsheet from running a file or model name as a formula.
// Some split a line at semicolons or tabs, whatever the file uses, so what
// follows one of those is treated as a cell of its own.
func plainCell(text string) string {
	var cell strings.Builder
	leading := text != "" && strings.ContainsRune("\t\r\n", rune(text[0]))
	for {
		part, end := text, strings.IndexAny(text, ";\t")
		if end >= 0 {
			part = text[:end+1]
		}
		if leading || startsFormula(part) {
			cell.WriteByte('\'')
			leading = false
		}
		cell.WriteString(part)
		if end < 0 {
			return cell.String()
		}
		text = text[end+1:]
	}
}

// startsFormula also knows the full-width signs, which some spreadsheets read
// as the plain ones.
func startsFormula(text string) bool {
	first, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(text, unicode.IsSpace))
	return strings.ContainsRune("=+-@＝＋－＠", first)
}
