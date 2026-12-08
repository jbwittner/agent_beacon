package claude

import (
	"strings"
	"time"
)

// Events : les événements pour lesquels beacon-hook est déclaré.
// PermissionRequest est synchrone ; les autres sont asynchrones (Claude
// n'attend pas le hook).
var Events = []string{
	"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "PostToolUse",
	"PostToolUseFailure", "PermissionDenied", "Notification", "Stop", "StopFailure", "SessionEnd",
}

// Délais des hooks côté Claude, en secondes.
const (
	asyncTimeoutS = 5
	maxHookS      = 600 // délai par défaut des hooks command
	marginS       = 60  // le hook attend plus longtemps que le serveur
)

// Settings : le bloc « hooks » de settings.json qui déclare hook (chemin
// absolu de beacon-hook) pour chaque événement. Le délai de
// PermissionRequest dépasse celui du serveur (serverTimeout) d'une minute,
// pour que ce soit toujours le serveur qui rende la main.
func Settings(hook string, serverTimeout time.Duration) map[string]any {
	permS := permissionTimeoutS(serverTimeout)
	cmd := shellQuote(hook)
	hooks := map[string]any{}
	for _, ev := range Events {
		h := map[string]any{"type": "command", "command": cmd, "timeout": asyncTimeoutS, "async": true}
		if ev == "PermissionRequest" {
			h = map[string]any{"type": "command", "command": cmd, "timeout": permS}
		}
		hooks[ev] = []any{map[string]any{"hooks": []any{h}}}
	}
	return map[string]any{"hooks": hooks}
}

// permissionTimeoutS : délai du hook de PermissionRequest, une minute de plus
// que le serveur, plafonné à 600 s.
func permissionTimeoutS(serverTimeout time.Duration) int {
	return min(int(serverTimeout/time.Second)+marginS, maxHookS)
}

// shellQuote : s entre apostrophes pour le shell qui lance le hook (le
// chemin du service contient « Application Support »).
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
