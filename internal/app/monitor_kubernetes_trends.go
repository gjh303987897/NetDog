package app

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/monitor"
)

const kubeTrendLimit = 60

type kubeTrendTarget struct {
	kind                          monitor.Inspection
	context, name, namespace, uid string
}

type kubeTrendPoint struct {
	at    int64
	usage monitor.KubeResource
	gap   bool
}

type kubeTrend struct {
	target kubeTrendTarget
	points []kubeTrendPoint
}

func (t *kubeTrend) record(sample *monitor.KubeSample) {
	last := len(t.points) - 1
	if sample == nil || sample.At.IsZero() || !validKubeTrendValue(sample.Usage.CPU) || !validKubeTrendValue(sample.Usage.Memory) {
		if last >= 0 && !t.points[last].gap {
			t.points = append(t.points, kubeTrendPoint{at: t.points[last].at, gap: true})
		}
		return
	}
	stamp := sample.At.Unix()
	if last >= 0 && stamp <= t.points[last].at {
		return
	}
	t.points = append(t.points, kubeTrendPoint{at: stamp, usage: sample.Usage})
	valid := 0
	for i := len(t.points) - 1; i >= 0; i-- {
		if !t.points[i].gap {
			valid++
		}
		if valid == kubeTrendLimit {
			t.points = slices.Clone(t.points[i:])
			break
		}
	}
}

func validKubeTrendValue(v float64) bool {
	return v >= 0 && !math.IsInf(v, 0)
}

func (t *kubeTrend) collect(kind monitor.Inspection, inventory monitor.Inventory) {
	if t.target.kind == "" || t.target.kind != kind {
		return
	}
	if inventory.Kubernetes == nil {
		t.record(nil)
		return
	}
	if inventory.Context != t.target.context {
		*t = kubeTrend{}
		return
	}
	data := inventory.Kubernetes
	if kind == monitor.KubernetesNodes && data.Nodes.Error == "" {
		for _, node := range data.Nodes.Items {
			if node.Name == t.target.name {
				t.record(node.Sample)
				return
			}
		}
	}
	if kind == monitor.KubernetesPods && data.Pods.Error == "" {
		for _, pod := range data.Pods.Items {
			if pod.Name == t.target.name && pod.Namespace == t.target.namespace && pod.UID == t.target.uid {
				t.record(pod.TotalUsage())
				return
			}
		}
	}
	t.record(nil)
}

func (a *App) kubernetesTrendControl(c *ui.Context, id string, target kubeTrendTarget, sample *monitor.KubeSample) {
	state := a.monitorData[id]
	target.context = state.Inventory.Context
	trend := state.KubeTrend
	show := trend.target == target
	label := "Show trends"
	if show {
		label = "Hide trends"
	}
	if ui.Button(c.Key("toggle-trend"), a.T(label)).MinHeight(36).Expanded(show).Clicked() {
		state = a.monitorData[id]
		state.KubeTrend = kubeTrend{}
		if !show {
			state.KubeTrend.target = target
			state.KubeTrend.record(sample)
		}
		a.monitorData[id] = state
		c.Invalidate()
	}
	if !show {
		return
	}
	points := trend.points
	if len(points) < 2 || points[0].at == points[len(points)-1].at {
		a.kubeCaption(c, a.T("Waiting for more samples"))
		return
	}
	theme := c.Theme()
	a.kubernetesTrendChart(c.Key("trend-cpu"), "CPU usage", points, theme.Accent, func(r monitor.KubeResource) float64 { return r.CPU }, kubeCPU)
	a.kubernetesTrendChart(c.Key("trend-memory"), "Memory usage", points, theme.Success, func(r monitor.KubeResource) float64 { return r.Memory }, kubeBytes)
}

func (a *App) kubernetesTrendChart(c *ui.Context, label string, points []kubeTrendPoint, ink ui.Color, value func(monitor.KubeResource) float64, format func(float64) string) {
	peak := 0.0
	for _, sample := range points {
		if !sample.gap {
			peak = max(peak, value(sample.usage))
		}
	}
	scale := peak
	if scale == 0 {
		scale = 1
	}
	first, last := points[0].at, points[len(points)-1].at
	ui.Text(c, a.T(label)+" · "+format(peak)).FontSize(11).TextColor(c.Theme().TextMuted)
	chart := ui.Box(c.Key("chart")).FillWidth().Height(44).Clip().Label(a.T(label))
	axis := updateTrendAxis(c, chart, first, last)
	border := c.Theme().Border
	chart.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Line(r.X, r.Y+r.H-1, r.X+r.W, r.Y+r.H-1, 1, border)
		var previous ui.Point
		connected := false
		for _, sample := range points {
			if sample.gap {
				connected = false
				continue
			}
			x := axis.x(r, sample.at)
			y := r.Y + 2 + float32(1-value(sample.usage)/scale)*(r.H-4)
			if connected {
				p.Line(previous.X, previous.Y, x, y, 1.5, ink)
			} else {
				p.Fill(ui.Rect{X: x - 1, Y: y - 1, W: 2, H: 2}, ink, 1)
			}
			if sample.at == last && !points[len(points)-1].gap && axis.emphasis > 0 {
				p.Fill(ui.Rect{X: x - 2, Y: y - 2, W: 4, H: 4}, ink.Alpha(axis.emphasis), 2)
			}
			previous, connected = ui.Point{X: x, Y: y}, true
		}
	})
	a.kubeCaption(c, time.Unix(first, 0).Local().Format("15:04:05")+" — "+time.Unix(last, 0).Local().Format("15:04:05"))
}
