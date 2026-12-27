//go:build !darwin

package probe

// startOf knows no process here: launchd and its jobs are only on a Mac. So each job is asked again.
func startOf(int) int64 { return 0 }
