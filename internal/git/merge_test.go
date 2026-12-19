package git

import (
	"os"
	"strings"
	"testing"
)

func setupMergeRepo(t *testing.T) (dir string, head string) {
	t.Helper()
	dir = t.TempDir()
	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.name", "test")
	runGit(t, dir, "config", "user.email", "test@example.com")

	if err := writeFile(dir+"/a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(dir+"/b.txt", "b\n"); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "init")

	runGit(t, dir, "checkout", "-q", "-b", "feature-conflict")
	if err := writeFile(dir+"/a.txt", "feature\n"); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "commit", "-am", "conflict change")

	runGit(t, dir, "checkout", "-q", "-")
	if err := writeFile(dir+"/a.txt", "main change\n"); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "commit", "-am", "main change")

	runGit(t, dir, "checkout", "-q", "-b", "feature-clean")
	if err := writeFile(dir+"/b.txt", "clean change\n"); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "commit", "-am", "clean change")

	runGit(t, dir, "checkout", "-q", "-")

	head = strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	return dir, head
}

func openService(t *testing.T, dir string) *RepositoryService {
	t.Helper()
	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(dir); err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}
	return svc
}

func TestMergeBranchDoesNotDiscardChanges(t *testing.T) {
	t.Run("dirty worktree is rejected and preserved", func(t *testing.T) {
		dir, head := setupMergeRepo(t)
		if err := writeFile(dir+"/a.txt", "dirty\n"); err != nil {
			t.Fatal(err)
		}
		svc := openService(t, dir)

		result, err := svc.MergeBranchWithResult("feature-clean")
		if err == nil {
			t.Fatalf("merge with uncommitted changes must be rejected, got result %+v", result)
		}
		data, readErr := os.ReadFile(dir + "/a.txt")
		if readErr != nil {
			t.Fatalf("read a.txt: %v", readErr)
		}
		if string(data) != "dirty\n" {
			t.Errorf("uncommitted change was discarded: a.txt = %q", string(data))
		}
		if newHead := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD")); newHead != head {
			t.Errorf("HEAD moved on rejected merge: %s -> %s", head, newHead)
		}
	})

	t.Run("dirty index is rejected and preserved", func(t *testing.T) {
		dir, head := setupMergeRepo(t)
		if err := writeFile(dir+"/c.txt", "staged\n"); err != nil {
			t.Fatal(err)
		}
		runGit(t, dir, "add", "c.txt")
		svc := openService(t, dir)

		_, err := svc.MergeBranchWithResult("feature-conflict")
		if err == nil {
			t.Fatal("merge with staged changes must be rejected")
		}
		data, readErr := os.ReadFile(dir + "/c.txt")
		if readErr != nil {
			t.Fatalf("read c.txt: %v", readErr)
		}
		if string(data) != "staged\n" {
			t.Errorf("staged change was discarded: c.txt = %q", string(data))
		}
		if newHead := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD")); newHead != head {
			t.Errorf("HEAD moved on rejected merge: %s -> %s", head, newHead)
		}
	})

	t.Run("diverged branch returns conflicts instead of failing", func(t *testing.T) {
		dir, _ := setupMergeRepo(t)
		svc := openService(t, dir)

		result, err := svc.MergeBranchWithResult("feature-conflict")
		if err != nil {
			t.Fatalf("diverged merge must return a conflict result, got error: %v", err)
		}
		if !result.HasConflicts {
			t.Fatalf("expected HasConflicts, got %+v", result)
		}
		found := false
		for _, f := range result.ConflictFiles {
			if f.Path == "a.txt" {
				found = true
			}
		}
		if !found {
			t.Errorf("expected a.txt in conflict files, got %+v", result.ConflictFiles)
		}
		if inProgress, err := svc.IsMergeInProgress(); err != nil || !inProgress {
			t.Errorf("merge should be in progress for resolution: inProgress=%v err=%v", inProgress, err)
		}
		if err := svc.AbortMerge(); err != nil {
			t.Fatalf("AbortMerge: %v", err)
		}
	})

	t.Run("clean merge succeeds", func(t *testing.T) {
		dir, _ := setupMergeRepo(t)
		svc := openService(t, dir)

		result, err := svc.MergeBranchWithResult("feature-clean")
		if err != nil {
			t.Fatalf("clean merge failed: %v", err)
		}
		if !result.Success || result.HasConflicts {
			t.Fatalf("expected successful merge, got %+v", result)
		}
		data, readErr := os.ReadFile(dir + "/b.txt")
		if readErr != nil {
			t.Fatalf("read b.txt: %v", readErr)
		}
		if string(data) != "clean change\n" {
			t.Errorf("merged content missing: b.txt = %q", string(data))
		}
	})
}
