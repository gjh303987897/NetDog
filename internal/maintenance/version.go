package maintenance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var releaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

// SetVersion stamps MyGo metadata in the ephemeral CI checkout before packaging.
func SetVersion(root, version string) error {
	version = strings.TrimPrefix(version, "v")
	if !releaseVersion.MatchString(version) {
		return fmt.Errorf("expected a release version such as v1.2.3, got %q", version)
	}
	path := filepath.Join(root, "mygo.json")
	var config map[string]json.RawMessage
	if err := readJSON(path, &config); err != nil {
		return err
	}
	config["version"], _ = json.Marshal(version)
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
