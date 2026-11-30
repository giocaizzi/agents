package layers

// goosWindows is the GOOS value of Windows.
const goosWindows = "windows"

// DefaultSystemDirs is the managed/system directory of each harness that has
// one on goos.
func DefaultSystemDirs(goos string, getenv func(string) string) map[string]string {
	dirs := map[string]string{}
	switch goos {
	case "darwin":
		dirs["claude"] = "/Library/Application Support/ClaudeCode"
		dirs["codex"] = "/etc/codex"
		dirs["opencode"] = "/Library/Application Support/opencode"
	case goosWindows:
		dirs["claude"] = `C:\Program Files\ClaudeCode`
		if getenv != nil {
			if pd := getenv("ProgramData"); pd != "" {
				dirs["opencode"] = pd + `\opencode`
			}
		}
	default:
		dirs["claude"] = "/etc/claude-code"
		dirs["codex"] = "/etc/codex"
		dirs["opencode"] = "/etc/opencode"
	}
	return dirs
}
