package app

import "testing"

func TestBreadcrumbPath(t *testing.T) {
	parts := []string{"/", "srv", "app", "logs"}
	for _, tc := range []struct {
		chosen int
		want   string
	}{
		{-1, "/"},
		{0, "/"},
		{1, "/srv"},
		{2, "/srv/app"},
		{99, "/srv/app/logs"},
	} {
		if got := breadcrumbPath(parts, tc.chosen); got != tc.want {
			t.Fatalf("chosen %d = %q, want %q", tc.chosen, got, tc.want)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	for _, tc := range []struct {
		size int64
		want string
	}{
		{512, "512 B"},
		{1536, "1.5 KB"},
		{2 << 20, "2.0 MB"},
	} {
		if got := formatBytes(tc.size); got != tc.want {
			t.Fatalf("formatBytes(%d) = %q, want %q", tc.size, got, tc.want)
		}
	}
}
