package git

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestCommitStatsRootAndSpacedPath(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.name", "test")
	runGit(t, dir, "config", "user.email", "test@example.com")
	if err := os.MkdirAll(dir+"/dir", 0o755); err != nil {
		t.Fatal(err)
	}

	if err := writeFile(dir+"/dir/a b.txt", "hello\n"); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "root")

	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(dir); err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	rootHash := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	rootDetail, err := svc.GetCommitDetail(rootHash)
	if err != nil {
		t.Fatalf("GetCommitDetail(root): %v", err)
	}
	if len(rootDetail.Stats) != 1 {
		t.Fatalf("root stats = %+v, want 1 entry", rootDetail.Stats)
	}
	if rootDetail.Stats[0].Path != "dir/a b.txt" {
		t.Errorf("root path = %q, want %q", rootDetail.Stats[0].Path, "dir/a b.txt")
	}
	if rootDetail.Stats[0].Status != "added" {
		t.Errorf("root status = %q, want %q", rootDetail.Stats[0].Status, "added")
	}
	if rootDetail.Stats[0].Additions != 1 {
		t.Errorf("root additions = %d, want 1", rootDetail.Stats[0].Additions)
	}

	if err := writeFile(dir+"/dir/a b.txt", "hello\nworld\n"); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "commit", "-am", "modify spaced path")

	modHash := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	modDetail, err := svc.GetCommitDetail(modHash)
	if err != nil {
		t.Fatalf("GetCommitDetail(modify): %v", err)
	}
	if len(modDetail.Stats) != 1 {
		t.Fatalf("modify stats = %+v, want 1 entry", modDetail.Stats)
	}
	if modDetail.Stats[0].Path != "dir/a b.txt" {
		t.Errorf("modify path = %q, want %q", modDetail.Stats[0].Path, "dir/a b.txt")
	}
	if modDetail.Stats[0].Status != "modified" {
		t.Errorf("modify status = %q, want %q", modDetail.Stats[0].Status, "modified")
	}
	if modDetail.Stats[0].Additions != 1 || modDetail.Stats[0].Deletions != 0 {
		t.Errorf("modify +%d/-%d, want +1/0", modDetail.Stats[0].Additions, modDetail.Stats[0].Deletions)
	}

	runGit(t, dir, "mv", "dir/a b.txt", "dir/c d.txt")
	runGit(t, dir, "commit", "-m", "rename spaced path")

	renHash := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	renDetail, err := svc.GetCommitDetail(renHash)
	if err != nil {
		t.Fatalf("GetCommitDetail(rename): %v", err)
	}
	var renamedFound bool
	for _, st := range renDetail.Stats {
		if st.Status == "renamed" && (st.Path == "dir/c d.txt" || st.Path == "dir/a b.txt") {
			renamedFound = true
		}
	}
	if !renamedFound {
		t.Errorf("rename stats = %+v, want an entry with status renamed for dir/c d.txt", renDetail.Stats)
	}
}