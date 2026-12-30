//go:build !unix

package versions

import "os"

func lock(*os.File) error { return nil }
