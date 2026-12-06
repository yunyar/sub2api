package claude

import (
	"regexp"
	"strconv"
	"strings"
)

var prefillModelVersion = regexp.MustCompile(`^claude-(?:opus|sonnet|haiku)-(\d+)(?:[-.](\d{1,2}))?(?:$|[-@])`)

// RejectsAssistantPrefill identifies Claude models that require a final user turn.
func RejectsAssistantPrefill(model string) bool {
	id := normalizeEffortModelID(model)
	for _, family := range []string{"claude-mythos-preview", "claude-mythos-5", "claude-fable-5"} {
		if id == family || strings.HasPrefix(id, family+"-") || strings.HasPrefix(id, family+".") || strings.HasPrefix(id, family+"@") {
			return true
		}
	}
	version := prefillModelVersion.FindStringSubmatch(id)
	if version == nil {
		return false
	}
	major, _ := strconv.Atoi(version[1])
	minor, _ := strconv.Atoi(version[2])
	return major > 4 || (major == 4 && minor >= 6)
}
