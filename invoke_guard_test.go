package crewai

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestNoDirectModelOrToolCalls keeps every model and tool call of the core
// behind the choke points in invoke.go (Plan/PLAN.hooks.md D-H11): hooks
// are dispatched there, so a direct call would silently bypass them.
func TestNoDirectModelOrToolCalls(t *testing.T) {
	direct := regexp.MustCompile(`\.LLM\.Call\(|\.CallWithTools\(ctx|\btool\.Call\(`)
	// llm_fallback.go is an LLM implementation: its calls happen inside
	// the model call that invoke.go already wrapped in hooks and events.
	allowed := map[string]bool{"invoke.go": true, "llm_fallback.go": true}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || allowed[f] {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if direct.MatchString(line) {
				t.Errorf("%s:%d: direct call outside invoke.go: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
