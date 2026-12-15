//go:build !linux

package relay

import "os"

func discardFileCache(*os.File, int64) {}
