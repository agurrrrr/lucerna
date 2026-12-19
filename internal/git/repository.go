package git

import (
	"errors"
	"fmt"
	"lucerna/internal/models"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// RepositoryService handles Git repository operations
type RepositoryService struct {
	mu   sync.RWMutex
	repo *git.Repository
	path string
}

// NewRepositoryService creates a new repository service
func NewRepositoryService() *RepositoryService {
	return &RepositoryService{}
}

// RefreshRepository re-opens the repository to get fresh refs
func (s *RepositoryService) RefreshRepository() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.path == "" {
		return fmt.Errorf("no repository opened")
	}

	// Re-open the repository to refresh internal state
	repo, err := git.PlainOpen(s.path)
	if err != nil {
		return fmt.Errorf("failed to refresh repository: %w", err)
	}

	s.repo = repo
	return nil
}

// OpenRepository opens a Git repository at the given path
func (s *RepositoryService) OpenRepository(path string) (*models.Repository, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Check if path exists
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, fmt.Errorf("path does not exist: %s", path)
	}

	// Open the repository
	repo, err := git.PlainOpen(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open repository: %w", err)
	}

	branchName, err := currentBranchName(repo)
	if err != nil {
		return nil, err
	}

	// Commit state is only updated once every step above has succeeded,
	// so a failed open never leaves the service pointing at the new path.
	s.repo = repo
	s.path = path

	return &models.Repository{
		Path:          path,
		Name:          filepath.Base(path),
		CurrentBranch: branchName,
		LastOpened:    time.Now(),
		IsBare:        false,
	}, nil
}

// currentBranchName returns the short name of HEAD's branch. A repository
// without commits has an unborn HEAD, which is reported as an empty branch.
func currentBranchName(repo *git.Repository) (string, error) {
	head, err := repo.Head()
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return "", nil
		}
		return "", fmt.Errorf("failed to get HEAD: %w", err)
	}
	return head.Name().Short(), nil
}

// GetStatus returns the current status of the repository using native git command
func (s *RepositoryService) GetStatus() (*models.RepositoryStatus, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.path == "" {
		return nil, fmt.Errorf("no repository opened")
	}

	// Get current branch
	branchCmd := exec.Command("git", "branch", "--show-current")
	branchCmd.Dir = s.path
	branchOutput, err := branchCmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to get current branch: %w", err)
	}
	branch := strings.TrimSpace(string(branchOutput))

	// -z makes git emit NUL-terminated entries with raw paths,
	// avoiding C quoting and escaping of non-ASCII file names
	statusCmd := exec.Command("git", "status", "--porcelain", "-z")
	statusCmd.Dir = s.path
	statusOutput, err := statusCmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to get status: %w", err)
	}

	var staged, modified, untracked []string

	fields := strings.Split(string(statusOutput), "\x00")
	for i := 0; i < len(fields); i++ {
		entry := fields[i]
		if len(entry) < 3 {
			continue
		}

		indexStatus := entry[0]
		workTreeStatus := entry[1]
		filePath := entry[3:]

		// Rename/copy entries carry the old path as the next NUL field
		if indexStatus == 'R' || indexStatus == 'C' {
			i++
		}

		// Staged files (index has changes)
		if indexStatus != ' ' && indexStatus != '?' {
			staged = append(staged, filePath)
		}

		// Modified files (worktree has changes, not staged)
		if workTreeStatus == 'M' || workTreeStatus == 'D' {
			modified = append(modified, filePath)
		}

		// Untracked files
		if indexStatus == '?' && workTreeStatus == '?' {
			untracked = append(untracked, filePath)
		}
	}

	return &models.RepositoryStatus{
		Branch:         branch,
		Ahead:          0,
		Behind:         0,
		StagedFiles:    staged,
		ModifiedFiles:  modified,
		UntrackedFiles: untracked,
	}, nil
}

// GetBranches returns all branches in the repository
func (s *RepositoryService) GetBranches() ([]models.Branch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.repo == nil {
		return nil, fmt.Errorf("no repository opened")
	}

	branches := []models.Branch{}

	// A repository without commits has an unborn HEAD and no branches yet.
	currentBranch, err := currentBranchName(s.repo)
	if err != nil {
		return nil, err
	}

	// Get all branches
	branchIter, err := s.repo.Branches()
	if err != nil {
		return nil, fmt.Errorf("failed to get branches: %w", err)
	}

	err = branchIter.ForEach(func(ref *plumbing.Reference) error {
		branchName := ref.Name().Short()

		// Get commit for this branch
		commit, err := s.repo.CommitObject(ref.Hash())
		if err != nil {
			return err
		}

		branches = append(branches, models.Branch{
			Name:      branchName,
			IsHead:    branchName == currentBranch,
			IsRemote:  false,
			Hash:      ref.Hash().String(),
			Author:    commit.Author.Name,
			Message:   commit.Message,
			Timestamp: commit.Author.When,
		})
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to iterate branches: %w", err)
	}

	return branches, nil
}

// IsValidRepository checks if a path contains a valid Git repository
func IsValidRepository(path string) bool {
	_, err := git.PlainOpen(path)
	return err == nil
}
