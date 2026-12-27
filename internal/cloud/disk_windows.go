package cloud

import "golang.org/x/sys/windows"

func diskInfo(dir string) (int64, int64) {
	p, err := windows.UTF16PtrFromString(dir)
	var total, free uint64
	if err != nil || windows.GetDiskFreeSpaceEx(p, &free, &total, nil) != nil {
		return -1, -1
	}
	return int64(total), int64(free)
}
