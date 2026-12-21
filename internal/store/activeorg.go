package store

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// maxConfigRead caps how much of Claude Desktop's config.json is read.
const maxConfigRead = 8 << 20

// Sources of an active-org mapping, as reported by ReadActiveOrgSources.
const (
	// SourceLastActive is config.json's lastKnownAccountUuid + lastActiveOrgUuid.
	SourceLastActive = "config.json"
	// SourceDispatch is a "<org>:<account>" pair of config.json's dispatchOffAccounts.
	SourceDispatch = "config.json dispatchOffAccounts"
	// SourcePluginList is a <userData>/plugin-list/<account>/<org>/ folder.
	SourcePluginList = "plugin-list folder"
)

// ActiveOrg is the organisation Claude Desktop shows for an account, and where
// that was read from.
type ActiveOrg struct {
	Org    string
	Source string
}

// ReadActiveOrgs returns, per account UUID, the organisation UUID Claude
// Desktop currently shows for it. It never fails: missing or corrupt files give
// an empty map. See ReadActiveOrgSources for the sources and their priority.
func ReadActiveOrgs(userData string) map[string]string {
	out := map[string]string{}
	for acc, a := range ReadActiveOrgSources(userData) {
		out[acc] = a.Org
	}
	return out
}

// ReadActiveOrgSources is ReadActiveOrgs plus the source of every mapping.
// Sources, in priority order (a later source never overwrites an earlier hit):
//
//  1. config.json: lastKnownAccountUuid -> lastActiveOrgUuid;
//  2. config.json: every dispatchOffAccounts entry of the form "<org>:<account>";
//  3. <userData>/plugin-list/<account>/<org>/, when an account has exactly one
//     organisation folder there.
//
// Only those three config.json keys are decoded; every other key (including
// oauth secrets) is discarded immediately and never retained.
func ReadActiveOrgSources(userData string) map[string]ActiveOrg {
	out := map[string]ActiveOrg{}
	if userData == "" {
		return out
	}
	set := func(acc, org, source string) {
		if !IsUUID(acc) || !IsUUID(org) {
			return
		}
		if _, ok := out[acc]; !ok {
			out[acc] = ActiveOrg{Org: org, Source: source}
		}
	}

	last, lastOrg, dispatch := readActiveOrgConfig(filepath.Join(userData, "config.json"))
	set(last, lastOrg, SourceLastActive)
	for _, pair := range dispatch {
		org, acc, ok := strings.Cut(pair, ":")
		if ok {
			set(acc, org, SourceDispatch)
		}
	}

	root := filepath.Join(userData, "plugin-list")
	accs, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	for _, a := range accs {
		if !IsUUID(a.Name()) || !isDir(filepath.Join(root, a.Name())) {
			continue
		}
		orgs, err := os.ReadDir(filepath.Join(root, a.Name()))
		if err != nil {
			continue
		}
		var found []string
		for _, o := range orgs {
			if IsUUID(o.Name()) && isDir(filepath.Join(root, a.Name(), o.Name())) {
				found = append(found, o.Name())
			}
		}
		if len(found) == 1 {
			set(a.Name(), found[0], SourcePluginList)
		}
	}
	return out
}

// readActiveOrgConfig returns lastKnownAccountUuid, lastActiveOrgUuid and
// dispatchOffAccounts from config.json; any problem yields zero values.
func readActiveOrgConfig(path string) (last, lastOrg string, dispatch []string) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxConfigRead))
	if err != nil {
		return "", "", nil
	}
	var c struct {
		Last     json.RawMessage `json:"lastKnownAccountUuid"`
		LastOrg  json.RawMessage `json:"lastActiveOrgUuid"`
		Dispatch json.RawMessage `json:"dispatchOffAccounts"`
	}
	if json.Unmarshal(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}), &c) != nil {
		return "", "", nil
	}
	// Each field is decoded on its own so one oddly typed value cannot hide the others.
	_ = json.Unmarshal(c.Last, &last)
	_ = json.Unmarshal(c.LastOrg, &lastOrg)
	_ = json.Unmarshal(c.Dispatch, &dispatch)
	return last, lastOrg, dispatch
}

// ActiveOrg returns the organisation Claude Desktop shows for account.
func (s *Store) ActiveOrg(account string) (string, bool) {
	org, ok := s.ActiveOrgs[account]
	return org, ok && org != ""
}

// IsEmpty reports whether the bucket holds no chats at all (no readable and no
// unreadable sidebar files). Such folders are leftovers, e.g. one that only
// holds scheduled-tasks.json.
func (b *Bucket) IsEmpty() bool { return len(b.Entries) == 0 && len(b.Unreadable) == 0 }

// PrimaryBucket returns the account's most active non-empty bucket (newest
// activity, then most chats), or nil when every bucket is empty.
func (a *Account) PrimaryBucket() *Bucket {
	var best *Bucket
	for _, b := range a.Buckets {
		if b.IsEmpty() {
			continue
		}
		switch {
		case best == nil:
			best = b
		case b.LastActivity() > best.LastActivity():
			best = b
		case b.LastActivity() == best.LastActivity() && len(b.Entries) > len(best.Entries):
			best = b
		}
	}
	return best
}
