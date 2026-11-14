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
