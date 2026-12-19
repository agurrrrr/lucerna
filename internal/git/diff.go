package git

import (
	"bufio"
	"fmt"
	"io"
	"lucerna/internal/models"
	"os/exec"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5"
)

// GetWorkingTreeDiff returns diff for working tree changes (unstaged + staged)
func (s *RepositoryService) GetWorkingTreeDiff(filePath string) (*models.FileDiff, error) {
	if s.repo == nil {
		return nil, fmt.Errorf("no repository opened")
	}

	worktree, err := s.repo.Worktree()
	if err != nil {
		return nil, fmt.Errorf("failed to get worktree: %w", err)
	}

	// Get HEAD commit
	head, err := s.repo.Head()
	if err != nil {
		return nil, fmt.Errorf("failed to get HEAD: %w", err)
	}

	commit, err := s.repo.CommitObject(head.Hash())
	if err != nil {
		return nil, fmt.Errorf("failed to get commit: %w", err)
	}

	// Get HEAD tree
	headTree, err := commit.Tree()
	if err != nil {
		return nil, fmt.Errorf("failed to get tree: %w", err)
	}

	// Get worktree root path
	_ = worktree.Filesystem.Root()

	// Get status for this file
	status, err := worktree.Status()
	if err != nil {
		return nil, fmt.Errorf("failed to get status: %w", err)
	}

	fileStatus := status.File(filePath)
	if fileStatus.Worktree == git.Unmodified && fileStatus.Staging == git.Unmodified {
		return nil, fmt.Errorf("file has no changes")
	}

	// Determine file status
	var diffStatus string
	if fileStatus.Worktree == git.Untracked {
		diffStatus = "added"
	} else if fileStatus.Staging == git.Deleted || fileStatus.Worktree == git.Deleted {
		diffStatus = "deleted"
	} else {
		diffStatus = "modified"
	}

	// Get file content from HEAD
	var oldContent string
	if diffStatus != "added" {
		file, err := headTree.File(filePath)
		if err == nil {
			oldContent, _ = file.Contents()
		}
	}

	// Get current file content
	var newContent string
	if diffStatus != "deleted" {
		file, err := worktree.Filesystem.Open(filePath)
		if err != nil {
			return nil, fmt.Errorf("failed to open %s: %w", filePath, err)
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", filePath, err)
		}
		newContent = string(data)
	}

	// Generate diff
	diff := generateDiff(oldContent, newContent, filePath)
	diff.Status = diffStatus

	return diff, nil
}

// GetCommitFileDiff returns diff for a specific file in a commit using native git command
func (s *RepositoryService) GetCommitFileDiff(commitHash, filePath string) (*models.FileDiff, error) {
	if s.path == "" {
		return nil, fmt.Errorf("no repository opened")
	}

	// Use git show to get the diff for a specific file in a commit
	// This shows only the changes, not the entire file
	cmd := exec.Command("git", "show", "--format=", "-p", "--unified=3", commitHash, "--", filePath)
	cmd.Dir = s.path
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to get diff: %w", err)
	}

	return parseGitDiff(string(output), filePath)
}

// parseGitDiff parses git diff output into FileDiff structure
func parseGitDiff(diffOutput, filePath string) (*models.FileDiff, error) {
	hunks := []models.DiffHunk{}
	var currentHunk *models.DiffHunk
	additions := 0
	deletions := 0
	status := "modified"

	scanner := bufio.NewScanner(strings.NewReader(diffOutput))
	for scanner.Scan() {
		line := scanner.Text()

		// Detect file status from diff header
		if strings.HasPrefix(line, "new file") {
			status = "added"
			continue
		}
		if strings.HasPrefix(line, "deleted file") {
			status = "deleted"
			continue
		}

		// Skip diff headers
		if strings.HasPrefix(line, "diff --git") ||
			strings.HasPrefix(line, "index ") {
			continue
		}

		// --- / +++ file headers only appear before the first @@; inside a
		// hunk a line like "---foo" is a deleted content line, not a header.
		if currentHunk == nil &&
			(strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++")) {
			continue
		}

		// Parse hunk header
		if strings.HasPrefix(line, "@@") {
			// Save previous hunk
			if currentHunk != nil {
				hunks = append(hunks, *currentHunk)
			}

			// Parse @@ -oldStart,oldLines +newStart,newLines @@
			currentHunk = &models.DiffHunk{
				Header: line,
				Lines:  []models.DiffLine{},
			}

			// Extract line numbers from header
			parts := strings.Split(line, " ")
			if len(parts) >= 3 {
				// Parse old range (-X,Y)
				oldRange := strings.TrimPrefix(parts[1], "-")
				if commaIdx := strings.Index(oldRange, ","); commaIdx != -1 {
					currentHunk.OldStart, _ = strconv.Atoi(oldRange[:commaIdx])
					currentHunk.OldLines, _ = strconv.Atoi(oldRange[commaIdx+1:])
				} else {
					currentHunk.OldStart, _ = strconv.Atoi(oldRange)
					currentHunk.OldLines = 1
				}

				// Parse new range (+X,Y)
				newRange := strings.TrimPrefix(parts[2], "+")
				if commaIdx := strings.Index(newRange, ","); commaIdx != -1 {
					currentHunk.NewStart, _ = strconv.Atoi(newRange[:commaIdx])
					currentHunk.NewLines, _ = strconv.Atoi(newRange[commaIdx+1:])
				} else {
					currentHunk.NewStart, _ = strconv.Atoi(newRange)
					currentHunk.NewLines = 1
				}
			}
			continue
		}

		// Skip if no current hunk
		if currentHunk == nil {
			continue
		}

		// Parse diff lines
		var diffLine models.DiffLine
		if strings.HasPrefix(line, "+") {
			diffLine.Type = "add"
			diffLine.Content = strings.TrimPrefix(line, "+")
			additions++
		} else if strings.HasPrefix(line, "-") {
			diffLine.Type = "delete"
			diffLine.Content = strings.TrimPrefix(line, "-")
			deletions++
		} else if strings.HasPrefix(line, " ") {
			diffLine.Type = "context"
			diffLine.Content = strings.TrimPrefix(line, " ")
		} else {
			// Handle lines without prefix (context lines)
			diffLine.Type = "context"
			diffLine.Content = line
		}

		currentHunk.Lines = append(currentHunk.Lines, diffLine)
	}

	// Add last hunk
	if currentHunk != nil {
		hunks = append(hunks, *currentHunk)
	}

	// Calculate line numbers for each line in hunks
	for i := range hunks {
		oldLine := hunks[i].OldStart
		newLine := hunks[i].NewStart
		for j := range hunks[i].Lines {
			switch hunks[i].Lines[j].Type {
			case "context":
				hunks[i].Lines[j].OldLine = oldLine
				hunks[i].Lines[j].NewLine = newLine
				oldLine++
				newLine++
			case "add":
				hunks[i].Lines[j].NewLine = newLine
				newLine++
			case "delete":
				hunks[i].Lines[j].OldLine = oldLine
				oldLine++
			}
		}
	}

	return &models.FileDiff{
		Path:      filePath,
		Status:    status,
		Additions: additions,
		Deletions: deletions,
		Hunks:     hunks,
		IsBinary:  false,
	}, nil
}

// splitLines splits content into lines. A trailing newline does not create
// an extra empty line: "a\nb\n" is two lines, not three.
func splitLines(content string) []string {
	if content == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// maxLCSCells caps the LCS dynamic programming table. Beyond it, the changed
// region is reported as a full delete+add instead of a line-accurate diff.
const maxLCSCells = 4_000_000

// generateDiff creates a FileDiff from old and new content using a
// longest-common-subsequence alignment so unchanged lines stay context.
func generateDiff(oldContent, newContent, path string) *models.FileDiff {
	if strings.IndexByte(oldContent, 0) >= 0 || strings.IndexByte(newContent, 0) >= 0 {
		return &models.FileDiff{Path: path, IsBinary: true}
	}

	oldLines := splitLines(oldContent)
	newLines := splitLines(newContent)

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

	var lines []models.DiffLine
	additions, deletions := 0, 0
	oldLine, newLine := 1, 1

	context := func(text string) {
		lines = append(lines, models.DiffLine{Type: "context", Content: text, OldLine: oldLine, NewLine: newLine})
		oldLine++
		newLine++
	}
	del := func(text string) {
		lines = append(lines, models.DiffLine{Type: "delete", Content: text, OldLine: oldLine})
		deletions++
		oldLine++
	}
	add := func(text string) {
		lines = append(lines, models.DiffLine{Type: "add", Content: text, NewLine: newLine})
		additions++
		newLine++
	}

	for i := 0; i < prefix; i++ {
		context(oldLines[i])
	}
	if len(oldMid)*len(newMid) <= maxLCSCells {
		emitAlignedDiff(oldMid, newMid, context, del, add)
	} else {
		for _, text := range newMid {
			add(text)
		}
		for _, text := range oldMid {
			del(text)
		}
	}
	for i := len(oldLines) - suffix; i < len(oldLines); i++ {
		context(oldLines[i])
	}

	hunks := []models.DiffHunk{}
	if len(lines) > 0 {
		hunks = append(hunks, models.DiffHunk{
			Header:   fmt.Sprintf("@@ -1,%d +1,%d @@", len(oldLines), len(newLines)),
			OldStart: 1,
			NewStart: 1,
			OldLines: len(oldLines),
			NewLines: len(newLines),
			Lines:    lines,
		})
	}

	return &models.FileDiff{
		Path:      path,
		Additions: additions,
		Deletions: deletions,
		Hunks:     hunks,
	}
}

// emitAlignedDiff walks the LCS table of oldMid/newMid and emits context and
// changed lines through the given emitters. Adds precede deletes so DiffViewer
// groups them as one change block.
func emitAlignedDiff(oldMid, newMid []string, context, del, add func(string)) {
	dp := make([][]int32, len(oldMid)+1)
	for i := range dp {
		dp[i] = make([]int32, len(newMid)+1)
	}
	for i := 1; i <= len(oldMid); i++ {
		for j := 1; j <= len(newMid); j++ {
			if oldMid[i-1] == newMid[j-1] {
				dp[i][j] = dp[i-1][j-1] + 1
			} else {
				dp[i][j] = max(dp[i-1][j], dp[i][j-1])
			}
		}
	}

	type edit struct {
		kind byte // 'c' context, 'd' delete, 'a' add
		text string
	}
	edits := make([]edit, 0, len(oldMid)+len(newMid))
	i, j := len(oldMid), len(newMid)
	for i > 0 || j > 0 {
		switch {
		case i > 0 && j > 0 && oldMid[i-1] == newMid[j-1]:
			edits = append(edits, edit{'c', oldMid[i-1]})
			i--
			j--
		case j > 0 && (i == 0 || dp[i][j-1] >= dp[i-1][j]):
			edits = append(edits, edit{'a', newMid[j-1]})
			j--
		default:
			edits = append(edits, edit{'d', oldMid[i-1]})
			i--
		}
	}

	for k := len(edits) - 1; k >= 0; k-- {
		switch edits[k].kind {
		case 'c':
			context(edits[k].text)
		case 'd':
			del(edits[k].text)
		case 'a':
			add(edits[k].text)
		}
	}
}
