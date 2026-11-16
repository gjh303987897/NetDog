package ffmpeglog

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed locales/zh-Hans.json
var chineseJSON []byte

var chinese = func() map[string]string {
	var messages map[string]string
	if err := json.Unmarshal(chineseJSON, &messages); err != nil {
		panic(err)
	}
	return messages
}()

func translate(locale, key string) string {
	switch strings.ToLower(locale) {
	case "zh", "zh-hans", "zh-cn", "zh-sg":
		if value, ok := chinese[key]; ok {
			return value
		}
	}
	return key
}
