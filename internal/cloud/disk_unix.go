//go:build linux || darwin

package cloud

import "golang.org/x/sys/unix"

func diskInfo(dir string) (int64, int64) {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return -1, -1
	}
	return int64(st.Blocks) * int64(st.Bsize), int64(st.Bavail) * int64(st.Bsize)
}
