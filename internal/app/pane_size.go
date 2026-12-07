package app

import (
	"math"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
)

const paneDividerSize = 1

type paneSize struct{ width, height float32 }

func (s paneSize) fits(minimum paneSize) bool {
	return s.width >= minimum.width && s.height >= minimum.height
}

func (s paneSize) along(direction domain.SplitDirection) float32 {
	if direction == domain.SplitHorizontal {
		return s.height
	}
	return s.width
}

func (s paneSize) withLength(direction domain.SplitDirection, length float32) paneSize {
	if direction == domain.SplitHorizontal {
		s.height = length
	} else {
		s.width = length
	}
	return s
}

func splitMinimum(direction domain.SplitDirection, first, second paneSize) paneSize {
	if direction == domain.SplitHorizontal {
		return paneSize{max(first.width, second.width), first.height + paneDividerSize + second.height}
	}
	return paneSize{first.width + paneDividerSize + second.width, max(first.height, second.height)}
}

type paneViewport struct {
	size  paneSize
	scale float32
}

type paneFontSize struct {
	size, scale float32
	family      string
	grid        paneSize
}

func (a *App) terminalGridMinimum() paneSize {
	size, scale := a.Settings.TerminalFontSize, a.paneViewport.scale
	if size <= 0 {
		size = 13
	}
	if scale <= 0 {
		scale = 1
	}
	family := terminalFontFamily(a.Settings.TerminalFont)
	if cached := a.paneFontSize; cached.size == size && cached.scale == scale && cached.family == family {
		return cached.grid
	}
	// Match the terminal's typeface and measure physical cells before
	// converting back to DIPs. Include its grid padding and the pane border.
	font := ui.Font{Family: family, Size: size, Weight: 400}
	metrics := font.Metrics()
	advance := float32(0)
	for _, glyph := range ui.Shape(" !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~", font) {
		advance = max(advance, glyph.Advance)
	}
	pixels := func(dips float32) float32 {
		return max(1, float32(math.Ceil(float64(dips*scale-0.05))))
	}
	grid := paneSize{
		width:  (40*pixels(advance)+2*pixels(6)+1)/scale + 2,
		height: (8*pixels(metrics.Ascent+metrics.Descent+metrics.LineGap)+2*pixels(4)+1)/scale + 2,
	}
	a.paneFontSize = paneFontSize{size: size, scale: scale, family: family, grid: grid}
	return grid
}

func (a *App) paneMinimum(id string) paneSize {
	if tool, ok := a.toolPanes[id]; ok {
		return a.toolMinimum(tool.kind)
	}
	return a.terminalMinimum()
}

func (a *App) terminalMinimum() paneSize {
	grid := a.terminalGridMinimum()
	// Allow extra space for transient session status and terminal hints.
	return paneSize{max(320, grid.width), grid.height + 48}
}

func (a *App) toolMinimum(kind toolKind) paneSize {
	if kind == toolMonitor {
		return paneSize{260, 180}
	}
	grid := a.terminalGridMinimum()
	return paneSize{max(300, grid.width), max(200, grid.height+48)}
}

type paneLayout struct {
	pane          *domain.Pane
	minimum       paneSize
	first, second *paneLayout
}

func measurePane(pane *domain.Pane, minimum func(string) paneSize) *paneLayout {
	layout := &paneLayout{pane: pane}
	if pane.Leaf() {
		layout.minimum = minimum(pane.SessionID)
	} else if len(pane.Children) == 2 {
		layout.first = measurePane(pane.Children[0], minimum)
		layout.second = measurePane(pane.Children[1], minimum)
		layout.minimum = splitMinimum(pane.Direction, layout.first.minimum, layout.second.minimum)
	}
	return layout
}

// divider returns the legal interval and preferred position in the usable
// space between the window edge and the divider's own thickness.
func (l *paneLayout) divider(room float32) (low, high, position float32) {
	first := l.first.minimum.along(l.pane.Direction)
	second := l.second.minimum.along(l.pane.Direction)
	if room < first+second {
		// An existing layout can outgrow the window after resizing or
		// restoring it. Share the shortage without rewriting saved ratios.
		position = room * (first / (first + second))
		return position, position, position
	}
	low, high = first, room-second
	return low, high, max(low, min(l.pane.Percent*room/100, high))
}

// Navigation uses the displayed shares, which can differ from the persisted
// preference when a subtree needs more space.
func (l *paneLayout) positioned(size paneSize) *domain.Pane {
	if l.first == nil {
		return l.pane
	}
	direction := l.pane.Direction
	room := max(0, size.along(direction)-paneDividerSize)
	_, _, position := l.divider(room)
	percent := float32(50)
	if room > 0 {
		percent = position * 100 / room
	}
	return &domain.Pane{Direction: direction, Percent: percent, Children: []*domain.Pane{
		l.first.positioned(size.withLength(direction, position)),
		l.second.positioned(size.withLength(direction, room-position)),
	}}
}

func (l *paneLayout) leafSize(id string, size paneSize) (paneSize, bool) {
	if l.first == nil {
		return size, l.pane.Leaf() && l.pane.SessionID == id
	}
	direction := l.pane.Direction
	room := max(0, size.along(direction)-paneDividerSize)
	_, _, position := l.divider(room)
	if first, ok := l.first.leafSize(id, size.withLength(direction, position)); ok {
		return first, true
	}
	return l.second.leafSize(id, size.withLength(direction, room-position))
}

func (a *App) positionedPanes(root *domain.Pane) *domain.Pane {
	if root == nil || a.paneViewport.scale <= 0 {
		return root
	}
	return measurePane(root, a.paneMinimum).positioned(a.paneViewport.size)
}

func (a *App) splitFits(root *domain.Pane, id string, direction domain.PaneDirection, added paneSize) bool {
	if a.mobile != nil || a.paneViewport.scale <= 0 {
		return true
	}
	axis := domain.SplitVertical
	if direction == domain.PaneUp || direction == domain.PaneDown {
		axis = domain.SplitHorizontal
	}
	// Each existing divider already allocates space to its children. Fit
	// both panes inside that allocation so the rest of the layout stays put.
	layout := measurePane(root, a.paneMinimum)
	available, found := layout.leafSize(id, a.paneViewport.size)
	return found && available.fits(splitMinimum(axis, a.paneMinimum(id), added))
}

type paneLimitNotice struct {
	root, session string
	message       i18n.Message
}

func (a *App) rejectPane(root, session string, message string) {
	a.paneLimit = &paneLimitNotice{root: root, session: session, message: i18n.M(message)}
	a.refresh()
}
