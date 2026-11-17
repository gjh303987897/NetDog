package domain

import (
	"math"
	"reflect"
	"testing"
)

func TestNormalizePaneProportions(t *testing.T) {
	for _, percent := range []float32{0, -10, 100, 150, float32(math.NaN()), float32(math.Inf(1)), 65} {
		root := &Pane{Direction: SplitVertical, Percent: percent, Children: []*Pane{{SessionID: "a"}, {SessionID: "b"}}}
		got := NormalizePane(root)
		want := float32(50)
		if percent == 65 {
			want = 65
		}
		if got == nil || got.Percent != want || got == root || got.Children[0] == root.Children[0] {
			t.Fatalf("normalize %v = %+v", percent, got)
		}
	}
}

func TestNormalizePaneRejectsBrokenTrees(t *testing.T) {
	cycle := &Pane{Direction: SplitHorizontal}
	cycle.Children = []*Pane{{SessionID: "a"}, cycle}
	for _, root := range []*Pane{
		nil, {}, {SessionID: ""},
		{Direction: SplitVertical, Children: []*Pane{{SessionID: "a"}, nil}},
		{Direction: SplitVertical, Children: []*Pane{{SessionID: "a"}, {SessionID: "a"}}},
		{Direction: "unknown", Children: []*Pane{{SessionID: "a"}, {SessionID: "b"}}},
		{Direction: SplitVertical, Children: []*Pane{{SessionID: "a"}, {SessionID: "b"}, {SessionID: "c"}}},
		cycle,
	} {
		if got := NormalizePane(root); got != nil {
			t.Fatalf("invalid layout accepted: %+v", got)
		}
	}
}

func TestSplitAndRemovePane(t *testing.T) {
	root := &Pane{SessionID: "a"}
	if !SplitPane(&root, "a", "b", SplitHorizontal) || root.Leaf() {
		t.Fatalf("root = %+v", root)
	}
	if !SplitPane(&root, "b", "c", SplitVertical) {
		t.Fatal("second split failed")
	}
	if got := PaneSessions(root); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("sessions = %v", got)
	}
	root, ok := RemovePane(root, "b")
	if !ok || !reflect.DeepEqual(PaneSessions(root), []string{"a", "c"}) {
		t.Fatalf("remove b = %+v, %v", root, ok)
	}
	root, ok = RemovePane(root, "c")
	if !ok || !root.Leaf() || root.SessionID != "a" {
		t.Fatalf("remove c = %+v, %v", root, ok)
	}
}

func TestRemoveMissingPane(t *testing.T) {
	root := &Pane{SessionID: "a"}
	next, ok := RemovePane(root, "missing")
	if ok || next != root {
		t.Fatalf("next = %+v, ok = %v", next, ok)
	}
}

func TestDirectionalSplitsAndNeighbors(t *testing.T) {
	for _, tc := range []struct {
		direction PaneDirection
		opposite  PaneDirection
		axis      SplitDirection
		before    bool
	}{
		{PaneLeft, PaneRight, SplitVertical, true},
		{PaneRight, PaneLeft, SplitVertical, false},
		{PaneUp, PaneDown, SplitHorizontal, true},
		{PaneDown, PaneUp, SplitHorizontal, false},
	} {
		t.Run(string(tc.direction), func(t *testing.T) {
			root := &Pane{SessionID: "original"}
			if !SplitPaneToward(&root, "original", "new", tc.direction) {
				t.Fatal("directional split failed")
			}
			if root.Direction != tc.axis || (root.Children[0].SessionID == "new") != tc.before || root.Percent != 50 {
				t.Fatalf("wrong axis, ordering or proportions: %+v", root)
			}
			if AdjacentPane(root, "original", tc.direction) != "new" || AdjacentPane(root, "new", tc.opposite) != "original" {
				t.Fatal("spatial navigation does not match visual placement")
			}
			if AdjacentPane(root, "new", tc.direction) != "" || AdjacentPane(root, "missing", tc.direction) != "" {
				t.Fatal("navigation wrapped or accepted a missing pane")
			}
			if SplitPaneToward(&root, "original", "new", tc.direction) ||
				SplitPaneToward(&root, "original", "original", tc.direction) ||
				SplitPaneToward(&root, "original", "bad", "unknown") {
				t.Fatal("invalid split changed the layout")
			}
		})
	}
}

func TestAdjacentPaneWithNestedUnequalSplits(t *testing.T) {
	root := &Pane{Direction: SplitVertical, Percent: 65, Children: []*Pane{
		{Direction: SplitHorizontal, Percent: 30, Children: []*Pane{{SessionID: "top-left"}, {SessionID: "bottom-left"}}},
		{Direction: SplitHorizontal, Percent: 60, Children: []*Pane{{SessionID: "top-right"}, {SessionID: "bottom-right"}}},
	}}
	for _, tc := range []struct {
		from      string
		direction PaneDirection
		want      string
	}{
		{"top-left", PaneRight, "top-right"},
		{"bottom-left", PaneRight, "bottom-right"},
		{"top-right", PaneLeft, "top-left"},
		{"bottom-right", PaneLeft, "bottom-left"},
		{"top-left", PaneDown, "bottom-left"},
		{"bottom-right", PaneUp, "top-right"},
		{"bottom-right", PaneDown, ""},
		{"top-left", PaneLeft, ""},
	} {
		if got := AdjacentPane(root, tc.from, tc.direction); got != tc.want {
			t.Fatalf("%s -> %s = %q, want %q", tc.from, tc.direction, got, tc.want)
		}
	}
}

func TestSwapPanesInEveryDirectionPreservesLayout(t *testing.T) {
	for _, direction := range []PaneDirection{PaneLeft, PaneRight, PaneUp, PaneDown} {
		t.Run(string(direction), func(t *testing.T) {
			root := &Pane{Direction: SplitVertical, Percent: 65, Children: []*Pane{
				{Direction: SplitHorizontal, Percent: 30, Children: []*Pane{{SessionID: "a"}, {SessionID: "b"}}},
				{Direction: SplitHorizontal, Percent: 60, Children: []*Pane{{SessionID: "c"}, {SessionID: "d"}}},
			}}
			from := map[PaneDirection]string{PaneLeft: "c", PaneRight: "a", PaneUp: "b", PaneDown: "a"}[direction]
			to := AdjacentPane(root, from, direction)
			before := NormalizePane(root)
			first, second := findPane(root, from), findPane(root, to)
			if to == "" || !SwapPanes(root, from, to) || first.SessionID != to || second.SessionID != from {
				t.Fatalf("swap %s from %s did not exchange the intended leaves", direction, from)
			}
			if root.Percent != 65 || root.Children[0].Percent != 30 || root.Children[1].Percent != 60 ||
				root.Direction != SplitVertical || root.Children[0].Direction != SplitHorizontal ||
				root.Children[1].Direction != SplitHorizontal {
				t.Fatal("swap changed split axes or proportions")
			}
			if !SwapPanes(root, from, to) || !reflect.DeepEqual(root, before) {
				t.Fatal("swapping the same sessions again did not restore the layout")
			}
		})
	}
}

func TestSwapPanesRejectsMissingAndIdenticalSessions(t *testing.T) {
	root := &Pane{Direction: SplitVertical, Percent: 40, Children: []*Pane{{SessionID: "a"}, {SessionID: "b"}}}
	before := NormalizePane(root)
	for _, ids := range [][2]string{{"", "a"}, {"a", ""}, {"a", "a"}, {"missing", "a"}, {"a", "missing"}} {
		if SwapPanes(root, ids[0], ids[1]) || !reflect.DeepEqual(root, before) {
			t.Fatal("invalid swap changed the layout")
		}
	}
	if SwapPanes(nil, "a", "b") {
		t.Fatal("nil layout accepted a swap")
	}
}
