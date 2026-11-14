package maintenance

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseVersionStamp(t *testing.T) {
	root := nativeFixture(t)
	for _, version := range []string{"v1.2.3", "1.2.3-rc.1", "1.2.3+build.2"} {
		if err := SetVersion(root, version); err != nil {
			t.Fatal(err)
		}
		var config struct {
			Name    string `json:"name"`
			Version string `json:"version"`
			Linux   struct {
				WebView *bool `json:"webview"`
			} `json:"linux"`
		}
		if err := readJSON(filepath.Join(root, "mygo.json"), &config); err != nil {
			t.Fatal(err)
		}
		if config.Version != strings.TrimPrefix(version, "v") || config.Name != "Native" || config.Linux.WebView == nil || *config.Linux.WebView {
			data, _ := json.Marshal(config)
			t.Fatalf("version stamp changed native configuration: %s", data)
		}
	}
	for _, version := range []string{"main", "v1.2", "1.2.3; echo unsafe", "01.2.3", ""} {
		if err := SetVersion(root, version); err == nil {
			t.Fatalf("invalid version accepted: %q", version)
		}
	}
}
