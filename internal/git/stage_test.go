package git

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func initRepoWithInitialCommit(t *testing.T) (*RepositoryService, string) {
	t.Helper()
	path := t.TempDir()

	repo, err := gogit.PlainInit(path, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}

	if err := os.WriteFile(filepath.Join(path, "seed.txt"), []byte("seed\n"), 0o644); err != nil {
		t.Fatalf("write seed file: %v", err)
	}

	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	if _, err := worktree.Add("seed.txt"); err != nil {
		t.Fatalf("Add seed: %v", err)
	}
	_, err = worktree.Commit("initial", &gogit.CommitOptions{
		Author: &object.Signature{Name: "Seed", Email: "seed@example.com", When: time.Now()},
	})
	if err != nil {
		t.Fatalf("initial commit: %v", err)
	}

	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(path); err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}
	return svc, path
}

func stageFile(t *testing.T, svc *RepositoryService, path, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(path, name), []byte(name+"\n"), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	if err := svc.StageFile(name); err != nil {
		t.Fatalf("StageFile: %v", err)
	}
}

func headAuthor(t *testing.T, path string) string {
	t.Helper()
	repo, err := gogit.PlainOpen(path)
	if err != nil {
		t.Fatalf("PlainOpen: %v", err)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatalf("Head: %v", err)
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		t.Fatalf("CommitObject: %v", err)
	}
	return commit.Author.Name + " <" + commit.Author.Email + ">"
}

func TestCreateCommitAuthorIdentity(t *testing.T) {
	t.Run("author args without local identity and no global config", func(t *testing.T) {
		emptyHome := t.TempDir()
		t.Setenv("HOME", emptyHome)
		t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
		t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)

		svc, path := initRepoWithInitialCommit(t)
		stageFile(t, svc, path, "a.txt")

		if _, err := svc.CreateCommit("with args", "Alice", "alice@example.com"); err != nil {
			t.Fatalf("CreateCommit: %v", err)
		}
		if got := headAuthor(t, path); got != "Alice <alice@example.com>" {
			t.Fatalf("author = %q, want %q", got, "Alice <alice@example.com>")
		}
	})

	t.Run("global git config fallback when args empty", func(t *testing.T) {
		home := t.TempDir()
		gitconfig := "[user]\n\tname = Global User\n\temail = global@example.com\n"
		if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(gitconfig), 0o644); err != nil {
			t.Fatalf("write .gitconfig: %v", err)
		}
		t.Setenv("HOME", home)
		t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
		t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)

		svc, path := initRepoWithInitialCommit(t)
		stageFile(t, svc, path, "b.txt")

		if _, err := svc.CreateCommit("global fallback", "", ""); err != nil {
			t.Fatalf("CreateCommit: %v", err)
		}
		if got := headAuthor(t, path); got != "Global User <global@example.com>" {
			t.Fatalf("author = %q, want %q", got, "Global User <global@example.com>")
		}
	})

	t.Run("author args take precedence over local repo identity", func(t *testing.T) {
		emptyHome := t.TempDir()
		t.Setenv("HOME", emptyHome)
		t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
		t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)

		svc, path := initRepoWithInitialCommit(t)

		repo, err := gogit.PlainOpen(path)
		if err != nil {
			t.Fatalf("PlainOpen: %v", err)
		}
		cfg, err := repo.Config()
		if err != nil {
			t.Fatalf("Config: %v", err)
		}
		cfg.User.Name = "Repo User"
		cfg.User.Email = "repo@example.com"
		if err := repo.SetConfig(cfg); err != nil {
			t.Fatalf("SetConfig: %v", err)
		}

		stageFile(t, svc, path, "c.txt")

		if _, err := svc.CreateCommit("args win", "Alice", "alice@example.com"); err != nil {
			t.Fatalf("CreateCommit: %v", err)
		}
		if got := headAuthor(t, path); got != "Alice <alice@example.com>" {
			t.Fatalf("author = %q, want %q", got, "Alice <alice@example.com>")
		}
	})
}
