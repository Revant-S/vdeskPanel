package secret

import (
	"strings"
	"testing"
)

func TestDiskSwapIn(t *testing.T) {
	const header = "Filename\t\t\t\tType\t\tSize\t\tUsed\t\tPriority\n"
	cases := map[string]struct {
		swaps  string
		onDisk bool
	}{
		"no swap":       {header, false},
		"zram only":     {header + "/dev/zram0  partition\t8039932\t0\t100\n", false},
		"swap file":     {header + "/swap.img   file\t4194300\t328000\t-2\n", true},
		"partition":     {header + "/dev/nvme0n1p8  partition\t8388604\t0\t-2\n", true},
		"zram and file": {header + "/dev/zram0  partition\t8039932\t0\t100\n/swap.img   file\t4194300\t0\t-2\n", true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			onDisk, err := diskSwapIn(strings.NewReader(c.swaps))
			if err != nil || onDisk != c.onDisk {
				t.Fatalf("diskSwapIn = %v, %v; want %v", onDisk, err, c.onDisk)
			}
		})
	}
}
