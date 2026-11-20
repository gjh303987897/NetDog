package database

import (
	"math"
	"strconv"
	"strings"
)

func Numeric(cell Cell) (float64, bool) {
	if cell.Null || cell.Binary || cell.Truncated {
		return 0, false
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(cell.Text), 64)
	return value, err == nil && !math.IsNaN(value) && !math.IsInf(value, 0)
}
