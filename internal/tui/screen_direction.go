package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/web-pruthvi-sigmasolve/ccswitch/internal/identity"
	"github.com/web-pruthvi-sigmasolve/ccswitch/internal/plan"
	"github.com/web-pruthvi-sigmasolve/ccswitch/internal/store"
)

// directionScreen lets the user choose the destination account.
type directionScreen struct {
	sh     *shared
	cands  []*store.Account
	cursor int
	fps    map[string]identity.Fingerprint
	notice string // why enter did nothing
}

func newDirectionScreen(sh *shared) *directionScreen {
	s := &directionScreen{sh: sh, cands: sortedAccounts(sh.store, sh.sourceAcc), fps: map[string]identity.Fingerprint{}}
	for _, a := range s.cands {
		s.fps[a.UUID] = identity.FingerprintOf(a)
	}
	return s
}

func (s *directionScreen) Init() tea.Cmd { return nil }

func (s *directionScreen) helpKeys() helpKeys { return directionKeys() }

func (s *directionScreen) Update(msg tea.Msg) (screen, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	sh := s.sh
	s.notice = ""
	switch k.String() {
	case "up", "k":
		s.cursor = max(s.cursor-1, 0)
	case "down", "j":
		s.cursor = min(s.cursor+1, len(s.cands)-1)
	case "q":
		return s, tea.Quit
	case "esc":
		return s, goTo(newAccountsScreen(sh, s.sourceIndex()))
	case "enter":
		if len(s.cands) == 0 {
			return s, nil
		}
		acc := s.cands[s.cursor]
		choice, err := sh.destFor(acc)
		if err != nil {
			s.notice = "Cannot choose a destination folder: " + err.Error()
			return s, nil
		}
		dst := choice.Bucket
		if sh.dest == nil || sh.dest.Key() != dst.Key() {
			sh.selected = map[string]bool{}
			sh.overrides = map[string]plan.Action{}
			sh.optsGen++
		}
		sh.destAcc, sh.dest, sh.destChoice = acc, dst, choice
		return s, goTo(newPickScreen(sh))
	}
	return s, nil
}

func (s *directionScreen) sourceIndex() int {
	for i, a := range s.sh.store.Accounts {
		if a == s.sh.sourceAcc {
			return i
		}
	}
	return 0
}

// orgNotes returns the destination line for acc ("Destination organisation
// 96388611… (reason)") and the warnings that apply to it: a destination that is
// not the organisation Claude Desktop shows, and a cross-organisation copy.
func (s *directionScreen) orgNotes(acc *store.Account) (line string, warnings []string) {
	choice, err := s.sh.destFor(acc)
	if err != nil {
		return "", nil
	}
	line = "Destination organisation " + shortOrg(choice.Bucket.OrgUUID) + s.sh.st.g.ellipsis + " (" + choice.Reason + ")"
	if choice.Warning != "" {
		warnings = append(warnings, choice.Warning)
	}
	if choice.Bucket.OrgUUID != s.sh.source.OrgUUID {
		warnings = append(warnings, "Different organization: connectors and settings tied to the organization may not match.")
	}
	return line, warnings
}

// shortOrg is the first 8 characters of an organisation UUID.
func shortOrg(u string) string {
	if len(u) > 8 {
		return u[:8]
	}
	return u
}

func (s *directionScreen) View() string {
	sh, st := s.sh, s.sh.st
	var b strings.Builder
	b.WriteString(st.title.Render("Direction") + "\n")
	b.WriteString(st.ruleLine(sh.width) + "\n")
	b.WriteString(st.bold.Render("FROM "+st.fit(sh.display(sh.sourceAcc), sh.width/2-6)) +
		"  " + st.g.arrow + "  " + st.bold.Render("TO ?") + "\n\n")
	b.WriteString(st.dim.Render("Choose the account to copy chats TO.") + "\n\n")
	visible := max((sh.avail-8)/3, 1)
	start := windowStart(s.cursor, len(s.cands), visible)
	for i := start; i < min(start+visible, len(s.cands)); i++ {
		a := s.cands[i]
		b.WriteString(sh.accountRow(a, s.fps[a.UUID], i == s.cursor, false) + "\n")
	}
	if len(s.cands) > 0 {
		line, warnings := s.orgNotes(s.cands[s.cursor])
		if line != "" {
			b.WriteString(st.dim.Render(st.fit(line, sh.width-2)) + "\n")
		}
		for _, w := range warnings {
			b.WriteString(st.warn.Render(st.wrap(st.g.conflict+" "+w, sh.width-2)) + "\n")
		}
	}
	if s.notice != "" {
		b.WriteString(st.bad.Render(st.wrap(s.notice, sh.width-2)) + "\n")
	}
	return b.String()
}
