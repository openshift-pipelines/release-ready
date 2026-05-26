package pacbuilder

import (
	"fmt"
	"strings"

	"github.com/openshift-pipelines/release-ready/internal/images"
)

func UpdateDockerfile(content string, pacBuilderRef string) (string, error) {
	if err := images.ValidateDigestRef(pacBuilderRef); err != nil {
		return "", err
	}
	lines := strings.SplitAfter(content, "\n")
	matches := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "ARG PAC_BUILDER=") {
			matches++
			newline := ""
			if strings.HasSuffix(line, "\n") {
				newline = "\n"
			}
			prefix := line[:strings.Index(line, "ARG PAC_BUILDER=")]
			lines[i] = fmt.Sprintf("%sARG PAC_BUILDER=%s%s", prefix, pacBuilderRef, newline)
		}
	}
	if matches == 0 {
		return "", fmt.Errorf("no ARG PAC_BUILDER= line found; this branch may build tkn-pac from source")
	}
	if matches > 1 {
		return "", fmt.Errorf("multiple ARG PAC_BUILDER= lines found; refusing ambiguous update")
	}
	return strings.Join(lines, ""), nil
}

func BuildUnifiedDiff(path, before, after string) string {
	beforeLines := strings.Split(strings.TrimSuffix(before, "\n"), "\n")
	afterLines := strings.Split(strings.TrimSuffix(after, "\n"), "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n", path)
	fmt.Fprintf(&b, "+++ b/%s\n", path)
	fmt.Fprintln(&b, "@@")
	max := len(beforeLines)
	if len(afterLines) > max {
		max = len(afterLines)
	}
	for i := 0; i < max; i++ {
		var oldLine, newLine string
		if i < len(beforeLines) {
			oldLine = beforeLines[i]
		}
		if i < len(afterLines) {
			newLine = afterLines[i]
		}
		switch {
		case i >= len(beforeLines):
			fmt.Fprintf(&b, "+%s\n", newLine)
		case i >= len(afterLines):
			fmt.Fprintf(&b, "-%s\n", oldLine)
		case oldLine == newLine:
			fmt.Fprintf(&b, " %s\n", oldLine)
		default:
			fmt.Fprintf(&b, "-%s\n", oldLine)
			fmt.Fprintf(&b, "+%s\n", newLine)
		}
	}
	return b.String()
}
