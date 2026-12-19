package git

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"lucerna/internal/models"
)

// GetStashes returns a list of all stashes
func (s *RepositoryService) GetStashes() ([]models.Stash, error) {
	if s.repo == nil {
		return nil, fmt.Errorf("no repository opened")
	}

	worktree, err := s.repo.Worktree()
	if err != nil {
		return nil, fmt.Errorf("failed to get worktree: %w", err)
	}

	// Use git CLI for stash operations (go-git doesn't support stash well).
	// Fields are separated by 0x1f because stash messages can contain "|".
	cmd := exec.Command("git", "stash", "list", "--format=%gd%x1f%gs%x1f%H%x1f%ct")
	cmd.Dir = worktree.Filesystem.Root()
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("failed to list stashes: %w", err)
	}

	if len(output) == 0 {
		return []models.Stash{}, nil
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	stashes := make([]models.Stash, 0, len(lines))

	for _, line := range lines {
		if line == "" {
			continue
		}

		parts := strings.SplitN(line, "\x1f", 4)
		if len(parts) < 4 {
			continue
		}

		gd := parts[0]
		if !strings.HasPrefix(gd, "stash@{") || !strings.HasSuffix(gd, "}") {
			continue
		}
		index, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(gd, "stash@{"), "}"))
		if err != nil {
			continue
		}

		timestampInt, err := strconv.ParseInt(parts[3], 10, 64)
		if err != nil {
			continue
		}

		branch, message := splitStashSubject(parts[1])

		stashes = append(stashes, models.Stash{
			Index:     index,
			Message:   message,
			Branch:    branch,
			Hash:      parts[2],
			Timestamp: time.Unix(timestampInt, 0),
		})
	}

	return stashes, nil
}

// splitStashSubject splits the stash reflog subject ("On <branch>: <message>"
// for stashes with a message, "WIP on <branch>: <sha> <subject>" for default
// stashes) into the branch name and the message. Branch names cannot contain
// ":", so the first ": " after the prefix is the split point.
func splitStashSubject(subject string) (branch, message string) {
	rest := subject
	switch {
	case strings.HasPrefix(rest, "WIP on "):
		rest = rest[len("WIP on "):]
	case strings.HasPrefix(rest, "On "):
		rest = rest[len("On "):]
	default:
		return "", subject
	}
	if i := strings.Index(rest, ": "); i >= 0 {
		return rest[:i], rest[i+2:]
	}
	return "", subject
}

// CreateStash creates a new stash with a message
func (s *RepositoryService) CreateStash(message string, includeUntracked bool) error {
	if s.repo == nil {
		return fmt.Errorf("no repository opened")
	}

	worktree, err := s.repo.Worktree()
	if err != nil {
		return fmt.Errorf("failed to get worktree: %w", err)
	}

	args := []string{"stash", "push"}
	if message != "" {
		args = append(args, "-m", message)
	}
	if includeUntracked {
		args = append(args, "-u")
	}

	cmd := exec.Command("git", args...)
	cmd.Dir = worktree.Filesystem.Root()
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to create stash: %w, output: %s", err, string(output))
	}

	return nil
}

// ApplyStash applies a stash by index
func (s *RepositoryService) ApplyStash(index int, pop bool) error {
	if s.repo == nil {
		return fmt.Errorf("no repository opened")
	}

	worktree, err := s.repo.Worktree()
	if err != nil {
		return fmt.Errorf("failed to get worktree: %w", err)
	}

	stashRef := fmt.Sprintf("stash@{%d}", index)

	var cmd *exec.Cmd
	if pop {
		cmd = exec.Command("git", "stash", "pop", stashRef)
	} else {
		cmd = exec.Command("git", "stash", "apply", stashRef)
	}

	cmd.Dir = worktree.Filesystem.Root()
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to apply stash: %w, output: %s", err, string(output))
	}

	return nil
}

// DropStash removes a stash by index
func (s *RepositoryService) DropStash(index int) error {
	if s.repo == nil {
		return fmt.Errorf("no repository opened")
	}

	worktree, err := s.repo.Worktree()
	if err != nil {
		return fmt.Errorf("failed to get worktree: %w", err)
	}

	stashRef := fmt.Sprintf("stash@{%d}", index)
	cmd := exec.Command("git", "stash", "drop", stashRef)
	cmd.Dir = worktree.Filesystem.Root()
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to drop stash: %w, output: %s", err, string(output))
	}

	return nil
}

// ClearStashes removes all stashes
func (s *RepositoryService) ClearStashes() error {
	if s.repo == nil {
		return fmt.Errorf("no repository opened")
	}

	worktree, err := s.repo.Worktree()
	if err != nil {
		return fmt.Errorf("failed to get worktree: %w", err)
	}

	cmd := exec.Command("git", "stash", "clear")
	cmd.Dir = worktree.Filesystem.Root()
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to clear stashes: %w, output: %s", err, string(output))
	}

	return nil
}
