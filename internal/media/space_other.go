//go:build !linux && !darwin

package media

import "math"

// freeBytes isn't implemented here, so MinFree never refuses anything.
func freeBytes(string) (uint64, error) { return math.MaxUint64, nil }
