package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initRepoWithTags(t *testing.T) string {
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

	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "first")

	return dir
}

func tagHash(t *testing.T, dir, name string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "--verify", "refs/tags/"+name)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("rev-parse refs/tags/%s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

func newCommit(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "add", ".")
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("git", "commit", "-m", "second")
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

func TestCreateTagRejectsExisting(t *testing.T) {
	cases := []struct {
		name    string
		message string
	}{
		{"lightweight", ""},
		{"annotated", "release notes"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := initRepoWithTags(t)
			newCommit(t, dir)

			svc := NewRepositoryService()
			if _, err := svc.OpenRepository(dir); err != nil {
				t.Fatalf("open repo: %v", err)
			}

			if err := svc.CreateTag("v1", "", ""); err != nil {
				t.Fatalf("first CreateTag: %v", err)
			}
			before := tagHash(t, dir, "v1")

			err := svc.CreateTag("v1", tc.message, "")
			if err == nil {
				t.Fatal(`CreateTag("v1") on existing tag: expected error, got nil`)
			}

			if after := tagHash(t, dir, "v1"); after != before {
				t.Errorf("tag v1 moved: got %s, want %s", after, before)
			}

			tags, err := svc.GetTags()
			if err != nil {
				t.Fatalf("GetTags: %v", err)
			}
			if len(tags) != 1 || tags[0].Name != "v1" || tags[0].Hash != before {
				t.Errorf("GetTags: unexpected tags: %+v", tags)
			}
		})
	}
}