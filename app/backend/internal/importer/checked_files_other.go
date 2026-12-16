//go:build !linux

package importer

import "io/fs"

func changeTime(fs.FileInfo) int64 { return 0 }
