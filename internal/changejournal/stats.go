package changejournal

import "strings"

const maxLineDiffCells = 1_000_000

// lineDiffStats counts the lines added and removed by the original agent change.
// Empty files contain no lines; a trailing newline does not add an extra line.
func lineDiffStats(before, after []byte) (added, removed int) {
	oldLines := fileLines(before)
	newLines := fileLines(after)

	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix &&
		oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}
	oldMid := oldLines[prefix : len(oldLines)-suffix]
	newMid := newLines[prefix : len(newLines)-suffix]
	if len(oldMid) == 0 && len(newMid) == 0 {
		return 0, 0
	}
	if len(oldMid) == 0 {
		return len(newMid), 0
	}
	if len(newMid) == 0 {
		return 0, len(oldMid)
	}
	if len(oldMid)*len(newMid) > maxLineDiffCells {
		return len(newMid), len(oldMid)
	}

	// LCS table over the changed middle section.
	dp := make([][]int, len(oldMid)+1)
	for i := range dp {
		dp[i] = make([]int, len(newMid)+1)
	}
	for i := len(oldMid) - 1; i >= 0; i-- {
		for j := len(newMid) - 1; j >= 0; j-- {
			if oldMid[i] == newMid[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < len(oldMid) && j < len(newMid) {
		switch {
		case oldMid[i] == newMid[j]:
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			removed++
			i++
		default:
			added++
			j++
		}
	}
	removed += len(oldMid) - i
	added += len(newMid) - j
	return added, removed
}

func fileLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	text := strings.TrimSuffix(string(data), "\n")
	return strings.Split(text, "\n")
}

func changeFor(e *Entry, status Status, reason string) Change {
	return Change{
		Path:      e.Path,
		Op:        e.Op,
		Status:    status,
		Reason:    reason,
		Additions: e.Additions,
		Deletions: e.Deletions,
	}
}
