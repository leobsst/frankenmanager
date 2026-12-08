package platform

import "io/fs"

// OwnerUID never tells on Windows, which has no user IDs.
func OwnerUID(fs.FileInfo) (int, bool) { return 0, false }
