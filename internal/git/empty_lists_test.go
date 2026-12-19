package git

import (
	"encoding/json"
	"testing"
)

func TestEmptyListsSerializeAsArray(t *testing.T) {
	dir := setupRepoWithKoreanFile(t)

	if err := writeFile(dir+"/empty.txt", ""); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "empty.txt")
	runGit(t, dir, "commit", "-m", "empty file")

	if err := writeFile(dir+"/untracked.txt", "untracked\n"); err != nil {
		t.Fatal(err)
	}

	svc := NewRepositoryService()
	if _, err := svc.OpenRepository(dir); err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	tags, err := svc.GetTags()
	if err != nil {
		t.Fatalf("GetTags: %v", err)
	}
	if got := mustMarshalJSON(t, tags); got != "[]" {
		t.Errorf("GetTags marshaled to %s, want []", got)
	}

	history, err := svc.GetFileHistory("untracked.txt", 100)
	if err != nil {
		t.Fatalf("GetFileHistory: %v", err)
	}
	if got := mustMarshalJSON(t, history); got != "[]" {
		t.Errorf("GetFileHistory marshaled to %s, want []", got)
	}

	blame, err := svc.GetFileBlame("empty.txt")
	if err != nil {
		t.Fatalf("GetFileBlame: %v", err)
	}
	if got := mustMarshalJSON(t, blame); got != "[]" {
		t.Errorf("GetFileBlame marshaled to %s, want []", got)
	}
}

func mustMarshalJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return string(data)
}
