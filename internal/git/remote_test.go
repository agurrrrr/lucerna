package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPushUpdatesTrackingRefForPushedBranch(t *testing.T) {
	remoteDir := t.TempDir()
	runGit := func(dir string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	runGit(remoteDir, "init", "--bare", "-b", "master")

	dir := t.TempDir()
	runGit(dir, "init", "-b", "master")
	runGit(dir, "config", "user.email", "test@test.local")
	runGit(dir, "config", "user.name", "Test")
	runGit(dir, "config", "commit.gpgsign", "false")

	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("a.txt", "a")
	runGit(dir, "add", ".")
	runGit(dir, "commit", "-m", "a")
	runGit(dir, "branch", "other")
	write("b.txt", "b")
	runGit(dir, "add", ".")
	runGit(dir, "commit", "-m", "b")

	runGit(dir, "remote", "add", "origin", remoteDir)

	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(dir); err != nil {
		t.Fatalf("open repository: %v", err)
	}

	headHash := runGit(dir, "rev-parse", "HEAD")
	otherHash := runGit(dir, "rev-parse", "refs/heads/other")
	if headHash == otherHash {
		t.Fatal("test setup: HEAD and other must differ")
	}

	if err := svc.Push("origin", "other", false); err != nil {
		t.Fatalf("push other: %v", err)
	}

	trackingHash := runGit(dir, "rev-parse", "refs/remotes/origin/other")
	if trackingHash != otherHash {
		t.Fatalf("refs/remotes/origin/other = %s, want %s (other branch, not HEAD %s)", trackingHash, otherHash, headHash)
	}
}
