package domain

import (
	"reflect"
	"testing"
)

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
