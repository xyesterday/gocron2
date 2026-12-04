package app

import (
	"fmt"
	"runtime"
)

// FormatVersion 格式化版本信息, 用于 -v / --version 输出
func FormatVersion(version, gitCommit, buildDate string) string {
	return fmt.Sprintf("   Version: %s\nGo Version: %s\nGit Commit: %s\n     Built: %s\n   OS/ARCH: %s/%s\n",
		version, runtime.Version(), gitCommit, buildDate, runtime.GOOS, runtime.GOARCH)
}
