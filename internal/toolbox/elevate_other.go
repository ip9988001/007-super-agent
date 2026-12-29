//go:build !windows

package toolbox

import "os"

// IsElevated：Unix 看有效 UID 是否为 0。
func IsElevated() bool { return os.Geteuid() == 0 }
