package app

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"fmt"
)

const (
	themeKey = "theme"
	// themeShownKey holds what was on screen last, which for "system" the
	// backend can't work out itself before the window is there.
	themeShownKey = "theme_shown"
)

// GetTheme returns the chosen theme, "dark", "light" or "system", or "" if the
// person has not chosen.
func (a *App) GetTheme() (string, error) {
	choice, err := a.store.GetConfig(themeKey)
	if err != nil {
		return "", fmt.Errorf("failed to read the theme: %w", err)
	}
	return choice, nil
}

// SaveTheme keeps the chosen theme and the one it shows right now. They have
// their own keys, outside the settings, so that saving the settings window
// can't put back an older theme.
func (a *App) SaveTheme(choice, shown string) error {
	if choice != "dark" && choice != "light" && choice != "system" {
		return fmt.Errorf("unknown theme %q", choice)
	}
	if shown != "dark" && shown != "light" {
		return fmt.Errorf("unknown theme %q", shown)
	}
	if err := a.store.SetConfig(themeKey, choice); err != nil {
		return fmt.Errorf("failed to save the theme: %w", err)
	}
	if err := a.store.SetConfig(themeShownKey, shown); err != nil {
		return fmt.Errorf("failed to save the theme: %w", err)
	}
	logger.Log.Debug("app: saved theme", "choice", choice, "shown", shown)
	return nil
}

// readTheme returns the saved theme keys, for a caller that deletes all config.
func (a *App) readTheme() (map[string]string, error) {
	saved := map[string]string{}
	for _, key := range []string{themeKey, themeShownKey} {
		value, err := a.store.GetConfig(key)
		if err != nil {
			return nil, fmt.Errorf("failed to read the theme: %w", err)
		}
		if value != "" {
			saved[key] = value
		}
	}
	return saved, nil
}

// writeTheme puts back what readTheme returned.
func (a *App) writeTheme(saved map[string]string) error {
	for key, value := range saved {
		if err := a.store.SetConfig(key, value); err != nil {
			return fmt.Errorf("failed to keep the theme: %w", err)
		}
	}
	return nil
}

// WindowBackground returns the colour to open the window with, before the page
// has any styles: --color-base of the theme that was shown last. It is a
// function, not a method, so that the window can't call it.
func WindowBackground(store *storage.SQLiteStore) (red, green, blue uint8) {
	shown, err := store.GetConfig(themeShownKey)
	if err != nil {
		logger.Log.Warn("app: failed to read the last theme", "error", err)
	}
	if shown == "light" {
		return 242, 242, 242
	}
	return 22, 22, 22
}
