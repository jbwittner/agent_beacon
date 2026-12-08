//go:build !unix

package access

import "os"

func ownedByMe(os.FileInfo) bool { return true }
