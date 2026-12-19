package git

import "testing"

func TestStashListPipeAndFields(t *testing.T) {
	dir := setupRepoWithKoreanFile(t)
	runGit(t, dir, "checkout", "-b", "work-branch")

	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(dir); err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	if err := writeFile(dir+"/base.txt", "plain change\n"); err != nil {
		t.Fatal(err)
	}
	if err := svc.CreateStash("plain", false); err != nil {
		t.Fatalf("CreateStash plain: %v", err)
	}

	if err := writeFile(dir+"/base.txt", "pipe change\n"); err != nil {
		t.Fatal(err)
	}
	if err := svc.CreateStash("with|pipe", false); err != nil {
		t.Fatalf("CreateStash with|pipe: %v", err)
	}

	stashes, err := svc.GetStashes()
	if err != nil {
		t.Fatalf("GetStashes: %v", err)
	}
	if len(stashes) != 2 {
		t.Fatalf("expected 2 stashes, got %d: %+v", len(stashes), stashes)
	}

	byIndex := map[int]struct {
		message string
		branch  string
	}{}
	for _, s := range stashes {
		byIndex[s.Index] = struct {
			message string
			branch  string
		}{s.Message, s.Branch}
	}

	if got := byIndex[0]; got.message != "with|pipe" || got.branch != "work-branch" {
		t.Fatalf("stash@{0} = %+v, want message %q branch %q", got, "with|pipe", "work-branch")
	}
	if got := byIndex[1]; got.message != "plain" || got.branch != "work-branch" {
		t.Fatalf("stash@{1} = %+v, want message %q branch %q", got, "plain", "work-branch")
	}
}
