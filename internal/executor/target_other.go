//go:build !windows

package executor

// resolveTarget has nothing to follow away from Windows; the package still
// builds for tooling.
func resolveTarget(string) (string, error) { return "", nil }
