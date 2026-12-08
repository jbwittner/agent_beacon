//go:build !darwin && !linux

package pty

import "os"

const tiocswinsz = 0

func open() (*os.File, string, error) { return nil, "", ErrUnsupported }
