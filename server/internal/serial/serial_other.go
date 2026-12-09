//go:build !darwin && !linux

package serial

func open(path string) (Port, error) { return nil, ErrUnsupported }
