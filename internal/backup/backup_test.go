package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/web-pruthvi-sigmasolve/ccswitch/internal/testutil"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRoundtripAndRestore(t *testing.T) {
	root := t.TempDir()
	orig := filepath.Join(t.TempDir(), "local_1.json")
	write(t, orig, `{"v":1}`)

	s, err := Begin(root, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add(orig, []byte(`{"v":1}`), "acct", "org", "local_1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(orig, []byte(`x`), "acct", "org", "local_1"); err == nil {
		t.Fatal("duplicate add accepted")
	}
	if err := s.Commit(); err != nil {
		t.Fatal(err)
	}
	bak := filepath.Join(s.Dir, "acct", "org", "local_1.json")
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("backup file: %v", err)
	}
	testutil.WantPerm(t, bak, 0o600)

	got, err := Latest(root)
	if err != nil || got.ID != s.ID || got.Note != "test" || len(got.Files) != 1 || got.Files[0].SessionID != "local_1" || got.Files[0].Size != 7 || got.Files[0].Kind != KindReplaced {
		t.Fatalf("latest: %+v %v", got, err)
	}

	write(t, orig, `{"v":2}`)
	if r, err := Restore(got, true); err != nil || len(r.Restored) != 1 {
		t.Fatal(r, err)
	}
	if b, _ := os.ReadFile(orig); string(b) != `{"v":2}` {
		t.Fatal("dry-run wrote")
	}
	if _, err := Restore(got, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(orig); string(b) != `{"v":1}` {
		t.Fatalf("not restored: %s", b)
	}
}

func TestRestoreDetectsCorruption(t *testing.T) {
	root := t.TempDir()
	orig := filepath.Join(t.TempDir(), "local_1.json")
	write(t, orig, `new`)
	s, _ := Begin(root, "")
	if err := s.Add(orig, []byte(`old`), "a", "o", "local_1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit(); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(s.Dir, "a", "o", "local_1.json"), "tampered")
	if _, err := Restore(s, false); err == nil || !strings.Contains(err.Error(), "corrupted") {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(orig); string(b) != "new" {
		t.Fatal("original modified despite corrupt backup")
	}
}

func TestListOrderPruneDiscard(t *testing.T) {
	root := t.TempDir()
	var ids []string
	for i := 0; i < 4; i++ {
		s, err := Begin(root, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Add("/x/local_1.json", []byte("d"), "a", "o", "local_1"); err != nil {
			t.Fatal(err)
		}
		if err := s.Commit(); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID)
	}
	sets, err := List(root)
	if err != nil || len(sets) != 4 {
		t.Fatal(len(sets), err)
	}
	for i, s := range sets {
		if s.ID != ids[3-i] {
			t.Fatalf("order: %d %s want %s", i, s.ID, ids[3-i])
		}
	}
	removed, err := Prune(root, 2)
	if err != nil || len(removed) != 2 {
		t.Fatal(removed, err)
	}
	sets, _ = List(root)
	if len(sets) != 2 || sets[0].ID != ids[3] || sets[1].ID != ids[2] {
		t.Fatalf("kept %+v", sets)
	}

	e, _ := Begin(root, "")
	if err := e.Discard(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.Dir); !os.IsNotExist(err) {
		t.Fatal("empty set not removed")
	}
	if sets, _ := List(t.TempDir() + "/missing"); len(sets) != 0 {
		t.Fatal("missing root")
	}
	if _, err := Latest(t.TempDir()); err == nil {
		t.Fatal("expected error for no backups")
	}
}

func TestRestoreAddedFiles(t *testing.T) {
	dir := t.TempDir()
	same := filepath.Join(dir, "local_same.json")
	changed := filepath.Join(dir, "local_changed.json")
	gone := filepath.Join(dir, "local_gone.json")
	write(t, same, `{"a":1}`)
	write(t, changed, `{"a":1}`)

	root := t.TempDir()
	s, err := Begin(root, "added")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{same, changed, gone} {
		if err := s.RecordAdded(p, []byte(`{"a":1}`), "acct", "org", filepath.Base(p)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecordAdded(same, []byte(`x`), "acct", "org", "dup"); err == nil {
		t.Fatal("duplicate record accepted")
	}
	if err := s.Commit(); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(s.Dir); len(ents) != 1 {
		t.Fatalf("added records must not store copies: %v", ents)
	}
	write(t, changed, `{"a":2}`)

	got, err := Latest(root)
	if err != nil || len(got.Files) != 3 || got.Files[0].Kind != KindAdded || got.Files[0].Backup != "" || got.Files[0].Size != 7 || got.Files[0].Sha256 == "" {
		t.Fatalf("latest: %+v %v", got, err)
	}

	// Dry run reports but does not remove.
	res, err := Restore(got, true)
	if err != nil || len(res.Removed) != 1 || len(res.KeptChanged) != 1 || len(res.Missing) != 1 {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	if _, err := os.Stat(same); err != nil {
		t.Fatal("dry run removed a file")
	}

	res, err = Restore(got, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 1 || res.Removed[0] != same || len(res.KeptChanged) != 1 || res.KeptChanged[0] != changed || len(res.Missing) != 1 || res.Missing[0] != gone || len(res.Restored) != 0 {
		t.Fatalf("result: %+v", res)
	}
	if _, err := os.Stat(same); !os.IsNotExist(err) {
		t.Fatal("unchanged added file not removed")
	}
	if b, _ := os.ReadFile(changed); string(b) != `{"a":2}` {
		t.Fatal("changed added file was touched")
	}
}

func TestRestoreOldManifestWithoutKind(t *testing.T) {
	root := t.TempDir()
	orig := filepath.Join(t.TempDir(), "local_1.json")
	write(t, orig, `new`)
	s, _ := Begin(root, "")
	if err := s.Add(orig, []byte(`old`), "a", "o", "local_1"); err != nil {
		t.Fatal(err)
	}
	s.Files[0].Kind = ""
	if err := s.Commit(); err != nil {
		t.Fatal(err)
	}
	res, err := Restore(s, false)
	if err != nil || len(res.Restored) != 1 {
		t.Fatal(res, err)
	}
	if b, _ := os.ReadFile(orig); string(b) != "old" {
		t.Fatalf("not restored: %s", b)
	}
}
