package paths

import "path/filepath"

func picturesDir(home string) string { return filepath.Join(home, "Pictures") }
