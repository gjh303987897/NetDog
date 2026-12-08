package app

import (
	"errors"
	"math"
	"os"
	"strconv"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/database"
	"netdog/internal/i18n"
)

func (a *App) exportDatabaseCSV(session *databaseSession) {
	if session.exporting {
		return
	}
	session.exporting = true
	result := session.result
	go func() {
		destination, err := saveDatabaseCSV(result)
		a.update(func() {
			if a.database.sessions[session.id] != session {
				return
			}
			session.exporting = false
			if err != nil {
				session.notice, session.failed = i18n.M("Could not export CSV: %s", err), true
			} else if destination != "" {
				session.notice, session.failed = i18n.M("CSV exported."), false
			}
		})
	}()
}

func saveDatabaseCSV(result database.Result) (string, error) {
	temp, err := os.CreateTemp("", "netdog-results-*.csv")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	if err := errors.Join(result.WriteCSV(temp), temp.Close()); err != nil {
		return "", err
	}
	return mygo.Dialog.SaveCopy(temp.Name(), "results.csv")
}

func (a *App) databaseChartView(c *ui.Context, session *databaseSession) {
	result := session.result
	if ui.Button(c, a.T("Back to results")).Height(40).Margin(4, 12).Clicked() {
		session.chart = false
		session.refocusGrid = true
	}
	// Include the column index in the selector because SQL can return duplicate headings.
	columns := make([]string, 0, len(result.Columns))
	indexes := make([]int, 0, len(result.Columns))
	for i, name := range result.Columns {
		for _, row := range result.Rows {
			if _, ok := database.Numeric(row[i]); ok {
				columns = append(columns, strconv.Itoa(i+1)+" · "+name)
				indexes = append(indexes, i)
				break
			}
		}
	}
	if len(indexes) == 0 {
		ui.Text(c, a.T("The result has no numeric values to plot.")).Padding(8, 12)
		return
	}
	session.series = min(session.series, len(columns)-1)
	selected := columns[session.series]
	bar, line := a.T("Bars"), a.T("Line")
	mode := bar
	if session.chartMode == "line" {
		mode = line
	}
	ui.Row(c).Padding(4, 12).Gap(8).FillWidth().Children(func() {
		if ui.Select(c, &selected, columns).Label(a.T("Chart column")).Grow(1).MinWidth(0).Height(40).Changed() {
			for i, name := range columns {
				if name == selected {
					session.series = i
					break
				}
			}
		}
		if ui.Select(c, &mode, []string{bar, line}).Label(a.T("Chart type")).Width(100).Height(40).Changed() {
			session.chartMode = "bars"
			if mode == line {
				session.chartMode = "line"
			}
		}
	})
	index := indexes[session.series]
	values := make([]float64, len(result.Rows))
	var low, high float64
	for i, row := range result.Rows {
		value, ok := database.Numeric(row[index])
		if !ok {
			values[i] = math.NaN()
			continue
		}
		values[i] = value
		low, high = min(low, value), max(high, value)
	}
	if low == high {
		high = 1
	}
	accent, border := c.Theme().Accent, c.Theme().Border
	lines := session.chartMode == "line"
	ui.Box(c.Key("database-chart")).Label(a.T("Chart of %s", result.Columns[index])).Grow(1).MinHeight(0).FillWidth().Margin(4, 12).Clip().Draw(func(p *ui.Painter, r ui.Rect) {
		drawDatabaseChart(p, r, values, low, high, lines, accent, border)
	})
	ui.Text(c, a.T("Row order · %s to %s", strconv.FormatFloat(low, 'g', 4, 64), strconv.FormatFloat(high, 'g', 4, 64))).Padding(4, 12).FontSize(12).TextColor(c.Theme().TextMuted)
}

func drawDatabaseChart(p *ui.Painter, r ui.Rect, values []float64, low, high float64, line bool, accent, border ui.Color) {
	if r.W < 8 || r.H < 12 || len(values) == 0 {
		return
	}
	r.X, r.Y, r.W, r.H = r.X+4, r.Y+6, r.W-8, r.H-12
	scale := max(math.Abs(low), math.Abs(high))
	low, high = low/scale, high/scale
	y := func(v float64) float32 { return r.Y + r.H*float32((high-v/scale)/(high-low)) }
	base := y(0)
	p.Line(r.X, base, r.X+r.W, base, 1, border)
	step := r.W / float32(len(values))
	var lastX, lastY float32
	previous := false
	for i, value := range values {
		if math.IsNaN(value) {
			previous = false
			continue
		}
		x, yv := r.X+(float32(i)+0.5)*step, y(value)
		if line {
			if previous {
				p.Line(lastX, lastY, x, yv, 1.5, accent)
			}
			if step >= 4 {
				p.Fill(ui.Rect{X: x - 1.5, Y: yv - 1.5, W: 3, H: 3}, accent, 1.5)
			}
			lastX, lastY, previous = x, yv, true
		} else {
			w := min(28, step*0.8)
			p.Fill(ui.Rect{X: x - w/2, Y: min(base, yv), W: w, H: max(1, max(base, yv)-min(base, yv))}, accent, 0)
		}
	}
}
