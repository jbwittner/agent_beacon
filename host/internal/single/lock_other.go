//go:build !unix

package single

import "os"

// Sans flock (Windows) : pas de protection contre une seconde instance. Le
// service n'existe que sous macOS pour l'instant.
func lockFile(*os.File) error { return nil }

func unlockFile(*os.File) {}
