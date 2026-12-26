//go:build !linux && !darwin

package assets

import "time"

func born(string) time.Time { return time.Time{} }
