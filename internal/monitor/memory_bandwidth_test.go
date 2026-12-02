package monitor

import (
	"strings"
	"testing"
)

func TestMemoryBandwidthRequiresAllControllerCounters(t *testing.T) {
	const data = `duration_time,uncore_imc_0/cas_count_read/,uncore_imc_0/cas_count_write/,uncore_imc_1/cas_count_read/,uncore_imc_1/cas_count_write/
500000000;ns;duration_time:u;500000000;100.00;;
1.5;MiB;uncore_imc_0/cas_count_read/;500000000;100.00;;
0;MiB;uncore_imc_0/cas_count_write/;500000000;100.00;;
2.5;MiB;uncore_imc_1/cas_count_read/;500000000;100.00;;
1.25;MiB;uncore_imc_1/cas_count_write/;500000000;100.00;;
`
	read, write := parseMemoryBandwidth(data)
	if read == nil || write == nil || *read != 8*(1<<20) || *write != 2.5*(1<<20) {
		t.Fatalf("incorrect bytes/s: %v, %v", read, write)
	}
	for _, sample := range []string{
		"",
		strings.Replace(data, "1.25;", "<not counted>;", 1),
		strings.Replace(data, "2.5;MiB", "2.5;KiB", 1),
		strings.TrimSuffix(data, "1.25;MiB;uncore_imc_1/cas_count_write/;500000000;100.00;;\n"),
	} {
		if read, write := parseMemoryBandwidth(sample); read != nil || write != nil {
			t.Fatal("partial or unsupported data produced a bandwidth reading")
		}
	}
}
