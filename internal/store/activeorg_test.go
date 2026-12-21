package store

import (
	"os"
	"path/filepath"
	"testing"
)

const (
	aoAcc1 = "e332681c-0000-4000-8000-000000000001"
	aoAcc2 = "34776b37-0000-4000-8000-000000000002"
	aoAcc3 = "4c08b7ca-0000-4000-8000-000000000003"
	aoOrg1 = "96388611-0000-4000-8000-000000000011"
	aoOrg2 = "3b5b6d17-0000-4000-8000-000000000012"
	aoOrg3 = "5d5d5d5d-0000-4000-8000-000000000013"
)

func writeAO(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadActiveOrgs(t *testing.T) {
	tests := []struct {
		name    string
		config  string // "" means no config.json
		plugins []string
		want    map[string]string
	}{
		{name: "no files", want: map[string]string{}},
		{name: "corrupt config", config: `{not json`, want: map[string]string{}},
		{
			name:   "last known account",
			config: `{"lastKnownAccountUuid":"` + aoAcc1 + `","lastActiveOrgUuid":"` + aoOrg1 + `","oauth:token":"secret"}`,
			want:   map[string]string{aoAcc1: aoOrg1},
		},
		{
			name:   "BOM tolerated",
			config: "\xEF\xBB\xBF" + `{"lastKnownAccountUuid":"` + aoAcc1 + `","lastActiveOrgUuid":"` + aoOrg1 + `"}`,
			want:   map[string]string{aoAcc1: aoOrg1},
		},
		{
			name:   "dispatchOffAccounts pairs",
			config: `{"dispatchOffAccounts":["` + aoOrg2 + `:` + aoAcc3 + `","` + aoOrg2 + `:` + aoAcc2 + `","` + aoOrg1 + `:` + aoAcc1 + `"]}`,
			want:   map[string]string{aoAcc1: aoOrg1, aoAcc2: aoOrg2, aoAcc3: aoOrg2},
		},
		{
			name: "last known wins over dispatch, first dispatch wins over later",
			config: `{"lastKnownAccountUuid":"` + aoAcc1 + `","lastActiveOrgUuid":"` + aoOrg1 + `",` +
				`"dispatchOffAccounts":["` + aoOrg2 + `:` + aoAcc1 + `","` + aoOrg2 + `:` + aoAcc2 + `","` + aoOrg3 + `:` + aoAcc2 + `"]}`,
			want: map[string]string{aoAcc1: aoOrg1, aoAcc2: aoOrg2},
		},
		{
			name: "malformed entries ignored",
			config: `{"lastKnownAccountUuid":"not-a-uuid","lastActiveOrgUuid":"` + aoOrg1 + `",` +
				`"dispatchOffAccounts":["garbage","` + aoOrg1 + `","` + aoOrg1 + `:nope","nope:` + aoAcc1 + `",42,"` + aoOrg2 + `:` + aoAcc2 + `"]}`,
			want: map[string]string{aoAcc2: aoOrg2}, // only the well-formed pair counts
		},
		{
			name:   "oddly typed field does not hide the others",
			config: `{"lastKnownAccountUuid":"` + aoAcc1 + `","lastActiveOrgUuid":"` + aoOrg1 + `","dispatchOffAccounts":"oops"}`,
			want:   map[string]string{aoAcc1: aoOrg1},
		},
		{
			name:    "plugin-list single org",
			plugins: []string{aoAcc1 + "/" + aoOrg1, aoAcc2 + "/" + aoOrg2, aoAcc2 + "/" + aoOrg3, "junk/" + aoOrg1},
			want:    map[string]string{aoAcc1: aoOrg1},
		},
		{
			name:    "config beats plugin-list",
			config:  `{"lastKnownAccountUuid":"` + aoAcc1 + `","lastActiveOrgUuid":"` + aoOrg1 + `"}`,
			plugins: []string{aoAcc1 + "/" + aoOrg2, aoAcc2 + "/" + aoOrg2},
			want:    map[string]string{aoAcc1: aoOrg1, aoAcc2: aoOrg2},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.config != "" {
				writeAO(t, dir, "config.json", tc.config)
			}
			for _, p := range tc.plugins {
				if err := os.MkdirAll(filepath.Join(dir, "plugin-list", filepath.FromSlash(p)), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			got := ReadActiveOrgs(dir)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("account %s: got %q want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestReadActiveOrgSourcesNamesSource(t *testing.T) {
	dir := t.TempDir()
	writeAO(t, dir, "config.json", `{"lastKnownAccountUuid":"`+aoAcc1+`","lastActiveOrgUuid":"`+aoOrg1+`","dispatchOffAccounts":["`+aoOrg2+`:`+aoAcc2+`"]}`)
	if err := os.MkdirAll(filepath.Join(dir, "plugin-list", aoAcc3, aoOrg3), 0o755); err != nil {
		t.Fatal(err)
	}
	got := ReadActiveOrgSources(dir)
	want := map[string]ActiveOrg{
		aoAcc1: {aoOrg1, SourceLastActive},
		aoAcc2: {aoOrg2, SourceDispatch},
		aoAcc3: {aoOrg3, SourcePluginList},
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("account %s: got %+v want %+v", k, got[k], v)
		}
	}
}

func TestStoreActiveOrgAndBucketIsEmpty(t *testing.T) {
	s := &Store{ActiveOrgs: map[string]string{aoAcc1: aoOrg1}}
	if org, ok := s.ActiveOrg(aoAcc1); !ok || org != aoOrg1 {
		t.Errorf("got %q %v", org, ok)
	}
	if _, ok := s.ActiveOrg(aoAcc2); ok {
		t.Error("unknown account must report false")
	}
	if _, ok := (&Store{}).ActiveOrg(aoAcc1); ok {
		t.Error("nil map must report false")
	}
	b := &Bucket{}
	if !b.IsEmpty() {
		t.Error("no entries: empty")
	}
	b.Unreadable = []UnreadableEntry{{Path: "x"}}
	if b.IsEmpty() {
		t.Error("unreadable entries count as content")
	}
	b = &Bucket{Entries: []*Entry{{SessionID: "local_x"}}}
	if b.IsEmpty() {
		t.Error("entries count as content")
	}
}
