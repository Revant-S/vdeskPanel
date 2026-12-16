package secret

import (
	"bufio"
	"io"
	"os"
	"strings"
)

// DiskSwapActive reports whether any active swap area is backed by storage. zram keeps swapped
// pages compressed in RAM, so they never reach disk. An unreadable swap list counts as disk.
func DiskSwapActive() bool {
	file, err := os.Open("/proc/swaps")
	if err != nil {
		return true
	}
	defer file.Close()
	onDisk, err := diskSwapIn(file)
	return err != nil || onDisk
}

func diskSwapIn(swaps io.Reader) (bool, error) {
	scanner := bufio.NewScanner(swaps)
	scanner.Scan()
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) > 0 && !strings.HasPrefix(fields[0], "/dev/zram") {
			return true, nil
		}
	}
	return false, scanner.Err()
}
