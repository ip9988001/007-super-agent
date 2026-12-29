//go:build !windows

package backup

import (
	"os"
	"testing"
)

// checkAskpassPlatform 是 Unix 平台断言：askpass 必须是带执行位的 sh 脚本。
func checkAskpassPlatform(t *testing.T, path string, _ []byte) {
	t.Helper()
	if st, err := os.Stat(path); err != nil {
		t.Fatalf("stat askpass: %v", err)
	} else if st.Mode().Perm()&0111 == 0 {
		t.Fatalf("askpass 脚本必须可执行（git 要 exec 它），当前权限 %04o", st.Mode().Perm())
	}
}
