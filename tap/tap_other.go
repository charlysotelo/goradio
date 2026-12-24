//go:build !linux

package tap

import (
	"errors"
	"os"
)

// Device is an open TAP interface.
type Device struct {
	*os.File
	Name string
}

// Open always fails: TAP devices as used here are a Linux feature.
func Open(name string) (*Device, error) {
	return nil, errors.New("tap: only supported on Linux")
}
