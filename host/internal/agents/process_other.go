//go:build !unix

package agents

// Hors Unix (Windows) : pas de vérification, un fichier laissé par un outil
// planté compte jusqu'à sa suppression. Le service n'existe que sous macOS
// pour l'instant.
func processAlive(int) bool { return true }
