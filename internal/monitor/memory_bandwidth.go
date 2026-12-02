package monitor

import (
	"math"
	"strconv"
	"strings"
)

// perf resolves the kernel's event aliases and converts the counts to MiB.
// Enumerate individual IMCs so a partial result cannot look like host bandwidth.
const linuxMemoryBandwidthScript = `export LC_ALL=C PERF_CONFIG=/dev/null
command -v perf >/dev/null 2>&1 || exit 0
events=duration_time
for d in /sys/bus/event_source/devices/uncore_imc_*; do
  name=${d##*/}
  case "${name#uncore_imc_}" in ''|*[!0-9]*) continue;; esac
  [ -d "$d" ] || continue
  for kind in read write; do
    event=$d/events/cas_count_$kind
    [ -r "$event" ] && [ -r "$event.scale" ] && [ -r "$event.unit" ] || exit 0
    IFS= read -r unit < "$event.unit"
    [ "$unit" = MiB ] || exit 0
    events="$events,$name/cas_count_$kind/"
  done
done
[ "$events" != duration_time ] || exit 0
printf '%s\n' "$events"
exec perf stat -a --no-big-num -x ';' -e "$events" -- sleep 0.5 2>&1
`

func parseMemoryBandwidth(output string) (read, write *float64) {
	header, rows, _ := strings.Cut(output, "\n")
	expected := make(map[string]bool)
	for _, name := range strings.Split(header, ",") {
		if name != "duration_time" && !(strings.HasPrefix(name, "uncore_imc_") &&
			(strings.HasSuffix(name, "/cas_count_read/") || strings.HasSuffix(name, "/cas_count_write/"))) {
			return nil, nil
		}
		expected[name] = true
	}
	if len(expected) < 3 {
		return nil, nil
	}
	var seconds, readMiB, writeMiB float64
	for line := range strings.SplitSeq(rows, "\n") {
		fields := strings.SplitN(line, ";", 6)
		if len(fields) < 5 {
			continue
		}
		event := strings.TrimSpace(fields[2])
		if strings.HasPrefix(event, "duration_time:") {
			event = "duration_time"
		}
		if !expected[event] {
			continue
		}
		count, err := strconv.ParseFloat(strings.TrimSpace(fields[0]), 64)
		if err != nil || count < 0 || math.IsNaN(count) || math.IsInf(count, 0) {
			return nil, nil
		}
		unit := strings.TrimSpace(fields[1])
		delete(expected, event)
		if event == "duration_time" {
			switch unit {
			case "ns":
				seconds = count / 1e9
			case "seconds", "sec", "s":
				seconds = count
			}
			continue
		}
		running, err := strconv.ParseFloat(strings.TrimSpace(fields[4]), 64)
		if err != nil || !(running > 0 && running <= 100) || unit != "MiB" {
			return nil, nil
		}
		if strings.HasSuffix(event, "/cas_count_read/") {
			readMiB += count
		} else {
			writeMiB += count
		}
	}
	if len(expected) != 0 || seconds < 0.1 {
		return nil, nil
	}
	readRate, writeRate := readMiB*(1<<20)/seconds, writeMiB*(1<<20)/seconds
	if math.IsInf(readRate, 0) || math.IsInf(writeRate, 0) {
		return nil, nil
	}
	return &readRate, &writeRate
}
