//go:build !darwin && !linux

package serial

func open(string, func() error) (Port, error) { return nil, ErrUnsupported }
