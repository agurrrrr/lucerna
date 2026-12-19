package git

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGitDiffContentLinesStartingDashes(t *testing.T) {
	dir := t.TempDir()

	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.name", "test")
	runGit(t, dir, "config", "user.email", "test@example.com")

	if err := writeFile(dir+"/f.txt", "--old comment\nkeep\n"); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "f.txt")
	runGit(t, dir, "commit", "-m", "init")

	if err := writeFile(dir+"/f.txt", "++new comment\nkeep\n"); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "commit", "-am", "change dashes")

	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(dir); err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	diff, err := svc.GetCommitFileDiff("HEAD", "f.txt")
	if err != nil {
		t.Fatalf("GetCommitFileDiff: %v", err)
	}

	if diff.Additions != 1 || diff.Deletions != 1 {
		t.Errorf("additions=%d deletions=%d, want 1/1", diff.Additions, diff.Deletions)
	}

	var hasDelete, hasAdd bool
	for _, h := range diff.Hunks {
		for _, l := range h.Lines {
			if l.Type == "delete" && l.Content == "--old comment" {
				hasDelete = true
			}
			if l.Type == "add" && l.Content == "++new comment" {
				hasAdd = true
			}
		}
	}
	if !hasDelete {
		t.Error("deleted line with content \"--old comment\" missing from hunk")
	}
	if !hasAdd {
		t.Error("added line with content \"++new comment\" missing from hunk")
	}
}
func runGitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}

func newTestRepo(t *testing.T, files map[string]string) (*RepositoryService, string) {
	t.Helper()
	dir := t.TempDir()
	runGitCmd(t, dir, "init", "-b", "main")
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "base")

	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(dir); err != nil {
		t.Fatal(err)
	}
	return svc, dir
}

func writeWorkFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWorkingTreeDiffAccuracy(t *testing.T) {
	t.Run("new file counts match line count", func(t *testing.T) {
		svc, dir := newTestRepo(t, map[string]string{"base.txt": "x\n"})
		writeWorkFile(t, dir, "new.txt", "a\nb\n")

		diff, err := svc.GetWorkingTreeDiff("new.txt")
		if err != nil {
			t.Fatal(err)
		}
		if diff.Additions != 2 || diff.Deletions != 0 {
			t.Errorf("got additions=%d deletions=%d, want 2/0", diff.Additions, diff.Deletions)
		}
		if diff.Status != "added" {
			t.Errorf("got status=%q, want added", diff.Status)
		}
	})

	t.Run("large file is not truncated", func(t *testing.T) {
		// ~1.6MB committed file (above the old 1MB read cap), then one line
		// appended: only the appended line may show up as an addition (a
		// truncated read would show the missing tail as deletions).
		var sb strings.Builder
		totalLines := 32000
		for i := 0; i < totalLines; i++ {
			sb.WriteString(fmt.Sprintf("%06d %s\n", i, strings.Repeat("x", 43)))
		}
		if sb.Len() <= 1024*1024 {
			t.Fatalf("fixture is only %d bytes, want over 1MB", sb.Len())
		}
		svc, dir := newTestRepo(t, map[string]string{"big.txt": sb.String()})
		writeWorkFile(t, dir, "big.txt", sb.String()+"appended\n")

		diff, err := svc.GetWorkingTreeDiff("big.txt")
		if err != nil {
			t.Fatal(err)
		}
		if diff.Additions != 1 || diff.Deletions != 0 {
			t.Errorf("got additions=%d deletions=%d, want 1/0", diff.Additions, diff.Deletions)
		}
		if len(diff.Hunks) != 1 || len(diff.Hunks[0].Lines) != totalLines+1 {
			t.Errorf("hunk lines=%d, want %d", len(diff.Hunks[0].Lines), totalLines+1)
		}
		last := diff.Hunks[0].Lines[totalLines]
		if last.Type != "add" || last.Content != "appended" {
			t.Errorf("last line = %q/%q, want add/appended", last.Type, last.Content)
		}
	})

	t.Run("insert line at top shows only that line as add", func(t *testing.T) {
		svc, dir := newTestRepo(t, map[string]string{"f.txt": "a\nb\nc\n"})
		writeWorkFile(t, dir, "f.txt", "new\na\nb\nc\n")

		diff, err := svc.GetWorkingTreeDiff("f.txt")
		if err != nil {
			t.Fatal(err)
		}
		if diff.Additions != 1 || diff.Deletions != 0 {
			t.Errorf("got additions=%d deletions=%d, want 1/0", diff.Additions, diff.Deletions)
		}
		if len(diff.Hunks) != 1 {
			t.Fatalf("got %d hunks, want 1", len(diff.Hunks))
		}
		var added []string
		contextCount := 0
		for _, l := range diff.Hunks[0].Lines {
			switch l.Type {
			case "add":
				added = append(added, l.Content)
				if l.NewLine != 1 {
					t.Errorf("add line NewLine=%d, want 1", l.NewLine)
				}
			case "context":
				contextCount++
			case "delete":
				t.Errorf("unexpected delete line %q", l.Content)
			}
		}
		if len(added) != 1 || added[0] != "new" {
			t.Errorf("added lines=%v, want [new]", added)
		}
		if contextCount != 3 {
			t.Errorf("context lines=%d, want 3", contextCount)
		}
	})

	t.Run("binary file is flagged", func(t *testing.T) {
		svc, dir := newTestRepo(t, map[string]string{"text.txt": "hello\n"})
		writeWorkFile(t, dir, "text.txt", "he\x00llo\nworld\n")
		writeWorkFile(t, dir, "blob.bin", "\x00\x01\x02")

		for _, name := range []string{"text.txt", "blob.bin"} {
			diff, err := svc.GetWorkingTreeDiff(name)
			if err != nil {
				t.Fatal(err)
			}
			if !diff.IsBinary {
				t.Errorf("%s: IsBinary=false, want true", name)
			}
		}
	})
}
