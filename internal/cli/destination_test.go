package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/web-pruthvi-sigmasolve/ccswitch/internal/config"
	"github.com/web-pruthvi-sigmasolve/ccswitch/internal/testutil"
)

const (
	accSrc   = "34776b37-0000-4000-8000-000000000001"
	accDst   = "e332681c-0000-4000-8000-000000000002"
	orgA     = "3b5b6d17-0000-4000-8000-00000000000a" // the source's org; leftover and empty at the destination
	orgB     = "96388611-0000-4000-8000-00000000000b" // the org Claude Desktop shows for the destination
	idIncid1 = "local_10000001-0000-4000-8000-000000000001"
	idIncid2 = "local_10000002-0000-4000-8000-000000000002"
	idIncid3 = "local_10000003-0000-4000-8000-000000000003"
)

// incident rebuilds the real-life layout: the destination account holds an empty
// leftover folder for the source's org (only scheduled-tasks.json) next to the
// folder Claude Desktop actually reads. appConfig is the app's config.json with
// DST, ORGB, SRC and ORGA replaced; "" writes none.
func incident(t *testing.T, appConfig string) *harness {
	t.Helper()
	fx := testutil.NewFixtureStore(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(fx.Home, ".claude"))
	t.Setenv("NO_COLOR", "1")
	h := &harness{t: t, fx: fx, cfgDir: t.TempDir(), paths: map[string]string{}}
	add := func(acc, org, id, cli, title string, act time.Duration) {
		fx.AddEntry(acc, org, testutil.Entry{SessionID: id, CLISessionID: cli, Title: title, Cwd: "/proj/x", LastActivityAt: ago(act)})
		fx.AddTranscript("/proj/x", cli)
	}
	add(accSrc, orgA, idIncid1, "cli-1", "First source chat", 2*time.Hour)
	add(accSrc, orgA, idIncid2, "cli-2", "Second source chat", 3*time.Hour)
	add(accDst, orgB, idIncid3, "cli-3", "Chat the app shows", 1*time.Hour)
	fx.WriteFile(filepath.Join(fx.AddBucket(accDst, orgA), "scheduled-tasks.json"), []byte("[]"))
	if appConfig != "" {
		fx.WriteFile(filepath.Join(fx.UserData, "config.json"),
			[]byte(strings.NewReplacer("DST", accDst, "ORGB", orgB, "SRC", accSrc, "ORGA", orgA).Replace(appConfig)))
	}
	cfg := &config.Config{Labels: map[string]string{accSrc: "kimaya", accDst: "personal"}, BackupRetention: 20}
	if err := cfg.Save(h.cfgDir); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestSyncTargetsActiveOrgNotEmptyLeftoverFolder(t *testing.T) {
	const reason = "(active org of the destination account)"
	for name, cfg := range map[string]string{
		"lastActiveOrgUuid": `{"lastKnownAccountUuid":"DST","lastActiveOrgUuid":"ORGB"}`,
		"dispatchOffAccounts only": `{"lastKnownAccountUuid":"SRC","lastActiveOrgUuid":"ORGA",` +
			`"dispatchOffAccounts":["ORGA:SRC","ORGB:DST"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := incident(t, cfg)
			out, errs, code := h.run("sync", "--from", "kimaya", "--to", "personal", "--all", "--dry-run")
			if code != 0 {
				t.Fatalf("code %d\n%s\n%s", code, out, errs)
			}
			contains(t, out, "Destination: personal/"+orgB[:8], reason, "2 to add", "Pass --org <uuid>")
			if strings.Contains(out, "Claude Desktop currently shows") {
				t.Errorf("no warning expected:\n%s", out)
			}
		})
	}
}

func TestSyncTargetsActiveOrgWritesFiles(t *testing.T) {
	h := incident(t, `{"lastKnownAccountUuid":"DST","lastActiveOrgUuid":"ORGB"}`)
	if _, errs, code := h.run("sync", "--from", "kimaya", "--to", "personal", "--all", "--yes"); code != 0 {
		t.Fatalf("code %d %s", code, errs)
	}
	sessions := filepath.Join(h.fx.UserData, "claude-code-sessions", accDst)
	for _, id := range []string{idIncid1, idIncid2} {
		if _, err := os.Stat(filepath.Join(sessions, orgB, id+".json")); err != nil {
			t.Errorf("chat missing in the active org: %v", err)
		}
		if _, err := os.Stat(filepath.Join(sessions, orgA, id+".json")); err == nil {
			t.Errorf("chat leaked into the leftover folder")
		}
	}
}

func TestSyncWithoutConfigFallsToPrimaryNonEmptyFolder(t *testing.T) {
	h := incident(t, "")
	out, errs, code := h.run("sync", "--from", "kimaya", "--to", "personal", "--all", "--dry-run")
	if code != 0 {
		t.Fatalf("code %d\n%s\n%s", code, out, errs)
	}
	contains(t, out, "Destination: personal/"+orgB[:8], "(most active folder)")
}

func TestSyncExplicitWrongOrgWarns(t *testing.T) {
	h := incident(t, `{"lastKnownAccountUuid":"DST","lastActiveOrgUuid":"ORGB"}`)
	out, _, code := h.run("sync", "--from", "kimaya", "--to", "personal", "--all", "--org", orgA, "--dry-run")
	if code != 0 {
		t.Fatalf("code %d\n%s", code, out)
	}
	contains(t, out, "Destination: personal/"+orgA[:8], "(--org flag)",
		"Claude Desktop currently shows organisation "+orgB[:8], "will not appear in its sidebar")
	if strings.Contains(out, "Pass --org <uuid>") {
		t.Errorf("hint is pointless once --org is given:\n%s", out)
	}

	out, _, _ = h.run("sync", "--from", "kimaya", "--to", "personal", "--all", "--org", orgA, "--dry-run", "--json")
	var got struct {
		DestinationOrg     string `json:"destinationOrg"`
		DestinationReason  string `json:"destinationReason"`
		DestinationWarning string `json:"destinationWarning"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	if got.DestinationOrg != orgA || got.DestinationReason != "--org flag" || !strings.Contains(got.DestinationWarning, "Claude Desktop currently shows") {
		t.Errorf("unexpected JSON: %+v", got)
	}

	// The active org gives no warning field at all.
	out, _, _ = h.run("sync", "--from", "kimaya", "--to", "personal", "--all", "--dry-run", "--json")
	if strings.Contains(out, "destinationWarning") {
		t.Errorf("destinationWarning must be omitted when there is none:\n%s", out)
	}
}

// TestSyncSameAccountDifferentOrg is the recovery path: chats that landed in a
// stale folder of an account move to the folder the app shows.
func TestSyncSameAccountDifferentOrg(t *testing.T) {
	h := incident(t, `{"lastKnownAccountUuid":"DST","lastActiveOrgUuid":"ORGB"}`)
	// Put two chats into the account's stale folder, as the old bug did.
	for _, id := range []string{idIncid1, idIncid2} {
		raw, err := os.ReadFile(filepath.Join(h.fx.UserData, "claude-code-sessions", accSrc, orgA, id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		h.fx.WriteFile(filepath.Join(h.fx.UserData, "claude-code-sessions", accDst, orgA, id+".json"), raw)
	}
	out, errs, code := h.run("sync", "--from", "personal", "--from-org", orgA, "--to", "personal", "--all", "--yes")
	if code != 0 {
		t.Fatalf("code %d\n%s\n%s", code, out, errs)
	}
	contains(t, out, "Destination: personal/"+orgB[:8], "2 to add")
	for _, id := range []string{idIncid1, idIncid2} {
		if _, err := os.Stat(filepath.Join(h.fx.UserData, "claude-code-sessions", accDst, orgB, id+".json")); err != nil {
			t.Errorf("chat not copied to the active org: %v", err)
		}
	}

	// Same folder on both sides is still refused.
	_, errs, code = h.run("sync", "--from", "personal", "--from-org", orgB, "--to", "personal", "--all", "--dry-run")
	if code != 1 || !strings.Contains(errs, "same folder") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
}

func TestListShowsOrgsAndActive(t *testing.T) {
	h := incident(t, `{"lastKnownAccountUuid":"DST","lastActiveOrgUuid":"ORGB"}`)
	out, _, code := h.run("list")
	if code != 0 {
		t.Fatalf("code %d", code)
	}
	contains(t, out, "orgs: "+orgB[:8], "(active, 1 chat)", orgA[:8], "(0 chats)")

	out, _, _ = h.run("list", "--json")
	var got []struct {
		UUID      string `json:"uuid"`
		ActiveOrg string `json:"activeOrg"`
		Buckets   []struct {
			Org    string `json:"org"`
			Active bool   `json:"active"`
		} `json:"buckets"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	for _, a := range got {
		switch a.UUID {
		case accDst:
			if a.ActiveOrg != orgB {
				t.Errorf("activeOrg = %q", a.ActiveOrg)
			}
			for _, b := range a.Buckets {
				if b.Active != (b.Org == orgB) {
					t.Errorf("bucket %s active=%v", b.Org, b.Active)
				}
			}
		case accSrc:
			if a.ActiveOrg != "" {
				t.Errorf("source activeOrg should be unknown, got %q", a.ActiveOrg)
			}
			for _, b := range a.Buckets {
				if b.Active {
					t.Errorf("no bucket may be active without a known org")
				}
			}
		}
	}
}

func TestDoctorShowsActiveOrg(t *testing.T) {
	h := incident(t, `{"lastKnownAccountUuid":"DST","lastActiveOrgUuid":"ORGB"}`)
	out, _, code := h.run("doctor")
	if code != 0 {
		t.Fatalf("code %d", code)
	}
	contains(t, out, "active org  "+accDst[:8], orgB[:8], "(config.json)", "active org  "+accSrc[:8], "unknown")
}
