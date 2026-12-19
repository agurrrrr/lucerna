package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initRepoWithBranches(t *testing.T) (string, map[string]string) {
	t.Helper()
	dir := t.TempDir()

	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	run("init", "-b", "main")
	run("config", "user.email", "test@test.local")
	run("config", "user.name", "Test")
	run("config", "commit.gpgsign", "false")

	commit := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-m", content)
	}

	commit("a.txt", "a")
	run("branch", "feat")
	run("branch", "other")
	run("checkout", "-b", "src")
	commit("b.txt", "b")

	hashes := map[string]string{}
	for _, branch := range []string{"main", "feat", "other", "src"} {
		hashes[branch] = run("rev-parse", branch)
	}
	return dir, hashes
}

func refHash(t *testing.T, dir, name string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--verify", "refs/heads/"+name)
	cmd.Dir = dir
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func TestCreateAndRenameBranchRejectsExisting(t *testing.T) {
	dir, hashes := initRepoWithBranches(t)

	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(dir); err != nil {
		t.Fatalf("open repo: %v", err)
	}

	mustHash := func(name string) string {
		h, err := refHash(t, dir, name)
		if err != nil {
			t.Fatalf("rev-parse %s: %v", name, err)
		}
		return h
	}

	// CreateBranch with an existing name must fail and leave the ref untouched.
	if err := svc.CreateBranch("feat"); err == nil {
		t.Fatal(`CreateBranch("feat") on existing branch: expected error, got nil`)
	}
	if got := mustHash("feat"); got != hashes["feat"] {
		t.Errorf("feat ref moved: got %s, want %s", got, hashes["feat"])
	}

	// CreateBranchFromCommit with an existing name must fail and leave the ref untouched.
	if err := svc.CreateBranchFromCommit("other", hashes["main"]); err == nil {
		t.Fatal(`CreateBranchFromCommit("other"): expected error, got nil`)
	}
	if got := mustHash("other"); got != hashes["other"] {
		t.Errorf("other ref moved: got %s, want %s", got, hashes["other"])
	}

	// RenameBranch onto an existing name must fail; both refs stay put.
	if err := svc.RenameBranch("src", "feat"); err == nil {
		t.Fatal(`RenameBranch("src","feat"): expected error, got nil`)
	}
	if got := mustHash("src"); got != hashes["src"] {
		t.Errorf("src ref changed: got %s, want %s", got, hashes["src"])
	}
	if got := mustHash("feat"); got != hashes["feat"] {
		t.Errorf("feat ref changed: got %s, want %s", got, hashes["feat"])
	}

	// Sanity: non-conflicting operations still succeed.
	if err := svc.CreateBranch("fresh"); err != nil {
		t.Errorf(`CreateBranch("fresh"): %v`, err)
	}
	if err := svc.RenameBranch("src", "renamed"); err != nil {
		t.Errorf(`RenameBranch("src","renamed"): %v`, err)
	}
	if got := mustHash("renamed"); got != hashes["src"] {
		t.Errorf("renamed ref: got %s, want %s", got, hashes["src"])
	}
	if _, err := refHash(t, dir, "src"); err == nil {
		t.Error("src ref still exists after rename")
	}
}