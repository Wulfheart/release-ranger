// Package semver simulates a parser failure only for the empty-repository fallback.
package semver

import (
	"errors"

	real "semver.test/original"
)

type Version = real.Version

var ErrFallback = errors.New("injected baseline parser error")

func NewVersion(s string) (*Version, error) {
	if s == "v0.0.0" {
		return nil, ErrFallback
	}
	return real.NewVersion(s)
}
