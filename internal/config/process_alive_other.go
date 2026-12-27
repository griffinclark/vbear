//go:build !unix && !windows

package config

// Unknown platforms fail closed rather than displacing a potentially active
// installer process.
func processAlive(_ int) bool { return true }
