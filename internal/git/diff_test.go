package git

import (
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