package core

import (
	"maps"
	"testing"
)

func TestCycleAdapterPlatforms(t *testing.T) {
	parallelTest(t)
	for name, platforms := range map[string]map[string]bool{
		"agy":      agyCyclePlatforms,
		"claude":   claudeEvidencedPlatforms,
		"codex":    codexEvidencedPlatforms,
		"deepseek": deepSeekCyclePlatforms,
		"grok":     grokCyclePlatforms,
		"opencode": openCodeCyclePlatforms,
	} {
		if !maps.Equal(platforms, map[string]bool{"linux": true, "darwin": true}) {
			t.Fatalf("%s platforms %v", name, platforms)
		}
	}
}
