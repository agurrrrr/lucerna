package git

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}

func setupRepoWithKoreanFile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.name", "test")
	runGit(t, dir, "config", "user.email", "test@example.com")

	base := dir + "/base.txt"
	if err := writeFile(base, "base\n"); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "base.txt")
	runGit(t, dir, "commit", "-m", "init")

	if err := writeFile(dir+"/한글 파일.txt", "한글 내용\n"); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}

func TestStatusNonASCIIPathUnquoted(t *testing.T) {
	dir := setupRepoWithKoreanFile(t)

	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(dir); err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	status, err := svc.GetStatus()
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}

	if len(status.UntrackedFiles) != 1 {
		t.Fatalf("expected 1 untracked file, got %d: %#v", len(status.UntrackedFiles), status.UntrackedFiles)
	}
	if got := status.UntrackedFiles[0]; got != "한글 파일.txt" {
		t.Fatalf("untracked path = %q, want %q", got, "한글 파일.txt")
	}

	if err := svc.StageFile("한글 파일.txt"); err != nil {
		t.Fatalf("StageFile: %v", err)
	}

	status, err = svc.GetStatus()
	if err != nil {
		t.Fatalf("GetStatus after stage: %v", err)
	}
	if len(status.StagedFiles) != 1 || status.StagedFiles[0] != "한글 파일.txt" {
		t.Fatalf("staged files = %#v, want [한글 파일.txt]", status.StagedFiles)
	}

	diff, err := svc.GetWorkingTreeDiff("한글 파일.txt")
	if err != nil {
		t.Fatalf("GetWorkingTreeDiff: %v", err)
	}
	var found bool
	for _, hunk := range diff.Hunks {
		for _, line := range hunk.Lines {
			if strings.Contains(line.Content, "한글 내용") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("diff missing content, hunks = %+v", diff.Hunks)
	}
}

func TestOpenRepositoryUnbornHead(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init")

	svc := NewRepositoryService()
	repo, err := svc.OpenRepository(dir)
	if err != nil {
		t.Fatalf("OpenRepository on repo without commits: %v", err)
	}
	if repo.CurrentBranch != "" {
		t.Errorf("CurrentBranch = %q, want empty for unborn HEAD", repo.CurrentBranch)
	}

	status, err := svc.GetStatus()
	if err != nil {
		t.Fatalf("GetStatus on repo without commits: %v", err)
	}
	if len(status.StagedFiles) != 0 || len(status.ModifiedFiles) != 0 || len(status.UntrackedFiles) != 0 {
		t.Errorf("fresh repo status = %+v, want empty", status)
	}
}

func TestOpenRepositoryFailureKeepsState(t *testing.T) {
	dir := setupRepoWithKoreanFile(t)

	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(dir); err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}
	before, err := svc.GetStatus()
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}

	notARepo := t.TempDir()
	if _, err := svc.OpenRepository(notARepo); err == nil {
		t.Fatal("OpenRepository on non-repo directory: expected error, got nil")
	}

	after, err := svc.GetStatus()
	if err != nil {
		t.Fatalf("GetStatus after failed open: %v", err)
	}
	if after.Branch != before.Branch {
		t.Errorf("branch changed after failed open: %q -> %q", before.Branch, after.Branch)
	}
	if len(after.UntrackedFiles) != len(before.UntrackedFiles) {
		t.Errorf("untracked files changed after failed open: %v -> %v", before.UntrackedFiles, after.UntrackedFiles)
	}
}
