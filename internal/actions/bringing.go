package actions

import (
	"context"
	"cullsnap/internal/permission"
	"fmt"
	"maps"
	"slices"
)

// The tools about recent folders and settings, and those that ask the person to
// bring photos in or to change how CullSnap works.

// maxShoots is how many recent folders a caller is told of.
const maxShoots = 30

type shootRow struct {
	ID     string `json:"id" sees:"-"`
	Path   string `json:"path,omitempty" sees:"names"`
	Photos int    `json:"photos,omitempty" sees:"exposure"`
	Date   string `json:"date,omitempty" sees:"exposure"`
}

type shootsResult struct {
	Shoots []shootRow `json:"shoots" sees:"-"`
}

// RowCount implements Rows.
func (r shootsResult) RowCount() int { return len(r.Shoots) }

// FirstRows implements Rows.
func (r shootsResult) FirstRows(n int) any { r.Shoots = r.Shoots[:n]; return r }

type settingRow struct {
	Setting string `json:"setting" sees:"-"`
	Value   string `json:"value" sees:"-"`
}

type settingsResult struct {
	Settings []settingRow `json:"settings" sees:"-"`
}

type openParams struct {
	Shoot  string `json:"shoot" jsonschema:"id of a folder of shoots_list"`
	Reason string `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type settingParams struct {
	Setting string `json:"setting" jsonschema:"a setting of settings_list"`
	Value   string `json:"value" jsonschema:"true or false"`
	Reason  string `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type showSettingsParams struct {
	Section string `json:"section" jsonschema:"general, appearance, import, export, ai, aiAnalysis, aiProviders, aiUse or storage"`
	Reason  string `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

// settingsSections are the sections that can be asked for.
var settingsSections = []string{"general", "appearance", "import", "export", "ai", "aiAnalysis", "aiProviders", "aiUse", "storage"}

func (r reader) shoots(ctx context.Context, c *Call, _ noParams) (shootsResult, error) {
	shoots, err := r.library.Shoots(ctx)
	if err != nil {
		return shootsResult{}, fmt.Errorf("failed to read the recent folders: %w", err)
	}
	result := shootsResult{Shoots: []shootRow{}}
	for _, shoot := range shoots[:min(len(shoots), maxShoots)] {
		row := shootRow{ID: c.IDs.Folder(shoot.Path), Photos: max(shoot.Photos, 0), Date: shoot.Date}
		// A scope that can't say what it may see is given no path at all.
		if bounded, ok := c.Scope.(Bounded); ok && bounded.Permitted(ctx, shoot.Path) {
			row.Path = c.path(shoot.Path)
		}
		result.Shoots = append(result.Shoots, row)
	}
	return result, nil
}

func (r reader) settings(ctx context.Context, _ *Call, _ noParams) (settingsResult, error) {
	values, err := r.library.Settings(ctx)
	if err != nil {
		return settingsResult{}, fmt.Errorf("failed to read the settings: %w", err)
	}
	result := settingsResult{Settings: []settingRow{}}
	for _, key := range slices.Sorted(maps.Keys(values)) {
		result.Settings = append(result.Settings, settingRow{Setting: key, Value: values[key]})
	}
	return result, nil
}

func (r reader) askOpen(ctx context.Context, c *Call, p openParams) (askResult, error) {
	folder, err := c.IDs.FolderPath(p.Shoot)
	if err != nil {
		return askResult{}, err
	}
	if folder == c.Folder {
		return askResult{}, Errorf(CodeRefused, "this folder is open already")
	}
	return ask(ctx, c, Ask{Kind: AskOpen, Files: []string{folder}, Reason: p.Reason})
}

func (r reader) askImport(ctx context.Context, c *Call, p askParams) (askResult, error) {
	return ask(ctx, c, Ask{Kind: AskImport, Reason: p.Reason})
}

func (r reader) askCloud(ctx context.Context, c *Call, p askParams) (askResult, error) {
	return ask(ctx, c, Ask{Kind: AskCloud, Reason: p.Reason})
}

func (r reader) askInstall(ctx context.Context, c *Call, p askParams) (askResult, error) {
	return ask(ctx, c, Ask{Kind: AskInstall, Reason: p.Reason})
}

// askSetting asks for one setting of the list. A name that is not on it is
// refused however it is written, as only the list's own spelling is looked up.
func (r reader) askSetting(ctx context.Context, c *Call, p settingParams) (askResult, error) {
	if !c.Allows(permission.Settings) {
		return askResult{}, switchedOff()
	}
	values, err := r.library.Settings(ctx)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to read the settings: %w", err)
	}
	now, ok := values[p.Setting]
	if !ok || !AskableSettings()[p.Setting] {
		return askResult{}, Errorf(CodeRefused, "this setting can't be asked for, settings_show_request opens Settings for the person")
	}
	if p.Value != "true" && p.Value != "false" {
		return askResult{}, Errorf(CodeInvalid, "value is true or false")
	}
	if p.Value == now {
		return askResult{}, Errorf(CodeRefused, "%s is %s already", p.Setting, now)
	}
	return ask(ctx, c, Ask{Kind: AskSetting, Name: p.Setting, Value: p.Value, Reason: p.Reason})
}

func (r reader) askShow(ctx context.Context, c *Call, p showSettingsParams) (askResult, error) {
	if !slices.Contains(settingsSections, p.Section) {
		return askResult{}, Errorf(CodeInvalid, "there is no such section")
	}
	return ask(ctx, c, Ask{Kind: AskShow, Name: p.Section, Reason: p.Reason})
}
