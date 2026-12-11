package app

import (
	"fmt"
	"os"
	"strings"

	"github.com/griggsjared/tm/internal/session"
)

type TmuxClient interface {
	IsAvailable() bool
	InsideTmux() bool
	Path() string
	Version() string
	NewSession(s *session.Session, detached bool) error
	AttachSession(s *session.Session) error
	SwitchSession(s *session.Session) error
	CurrentSession() string
}

type SessionFinder interface {
	Find(name string) (*session.Session, error)
	List(onlyActive bool) []*session.Session
	ListExcluding(onlyExisting bool, exclude string) []*session.Session
}

type FzfClient interface {
	IsAvailable() bool
	Path() string
	Version() string
	Select(items []string, query string) (int, bool, error)
}

type App struct {
	version       string
	debug         bool
	tmuxClient    TmuxClient
	fzfClient     FzfClient
	sessionFinder SessionFinder
}

func New(tc TmuxClient, fc FzfClient, ss SessionFinder, debug bool, version string) *App {
	return &App{
		version:       version,
		debug:         debug,
		tmuxClient:    tc,
		fzfClient:     fc,
		sessionFinder: ss,
	}
}

func (a *App) Run(query string) int {
	if query == "version" {
		fmt.Println("tm version", a.version)
		return 0
	}

	if query == "status" {
		return a.runStatus()
	}

	if !a.tmuxClient.IsAvailable() {
		fmt.Fprintln(os.Stderr, "Error: tmux not found. Install tmux or set TM_TMUX_PATH.")
		return 1
	}

	currentSession := a.currentSession()

	if query == "" {
		if err := a.runInteractive(currentSession); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			return 1
		}
		return 0
	}

	if err := a.runWithQuery(query, currentSession); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	return 0
}

func (a *App) currentSession() string {
	if a.tmuxClient.InsideTmux() {
		return a.tmuxClient.CurrentSession()
	}
	return ""
}

func (a *App) runStatus() int {
	exitCode := 0

	printStatusLine("tm", fmt.Sprintf("ok (%s)", a.version))

	if a.tmuxClient.IsAvailable() {
		status := fmt.Sprintf("ok (%s)", a.tmuxClient.Path())
		if v := a.tmuxClient.Version(); v != "" {
			status = fmt.Sprintf("ok (%s, %s)", v, a.tmuxClient.Path())
		}
		printStatusLine("tmux", status)
	} else {
		printStatusLine("tmux", "missing")
		exitCode = 1
	}

	if a.fzfClient.IsAvailable() {
		status := fmt.Sprintf("ok (%s) (optional)", a.fzfClient.Path())
		if v := a.fzfClient.Version(); v != "" {
			status = fmt.Sprintf("ok (%s, %s) (optional)", v, a.fzfClient.Path())
		}
		printStatusLine("fzf", status)
	} else {
		printStatusLine("fzf", "missing (optional)")
	}

	return exitCode
}

func (a *App) runInteractive(currentSession string) error {
	sessions := a.sessionFinder.ListExcluding(false, currentSession)
	selected, err := a.selectSession(sessions, "")
	if err != nil {
		return err
	}
	if selected != nil {
		if err := a.attachToSession(selected); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) runWithQuery(query, currentSession string) error {
	if a.handleBuiltinCommand(query) {
		return nil
	}

	// Try exact match first
	session, err := a.sessionFinder.Find(query)
	if err != nil {
		return fmt.Errorf("error finding session: %w", err)
	}
	if session != nil {
		return a.attachToSession(session)
	}

	// No exact match - filter by prefix
	allSessions := a.sessionFinder.ListExcluding(false, currentSession)
	matches := filterSessions(allSessions, query)

	if len(matches) == 1 {
		// Single prefix match - attach directly
		return a.attachToSession(matches[0])
	}

	// 0 or >1 matches - need selection
	selected, err := a.selectSession(allSessions, query)
	if err != nil {
		return err
	}
	if selected != nil {
		return a.attachToSession(selected)
	}

	return nil
}

func (a *App) selectSession(sessions []*session.Session, query string) (*session.Session, error) {
	if len(sessions) == 0 {
		if query == "" {
			fmt.Println("No sessions available")
		} else {
			fmt.Printf("No sessions matching %q\n", query)
		}
		return nil, nil
	}

	if a.fzfClient.IsAvailable() {
		items := make([]string, len(sessions))
		for i, s := range sessions {
			items[i] = formatSessionLine(s)
		}

		idx, ok, err := a.fzfClient.Select(items, query)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil // user cancelled
		}

		return sessions[idx], nil
	}

	// No fzf - print list
	fmt.Println("Available sessions:")
	for _, s := range sessions {
		fmt.Println(formatSessionLine(s))
	}
	fmt.Printf("\nProvide a more specific name (query: %q)\n", query)
	return nil, nil
}

func (a *App) attachToSession(s *session.Session) error {
	if a.tmuxClient.InsideTmux() {
		if !s.Exists {
			a.debugMsg(fmt.Sprintf("Creating new session: %s", s.Name))
			if err := a.tmuxClient.NewSession(s, true); err != nil {
				return fmt.Errorf("error creating session: %w", err)
			}
		}
		a.debugMsg(fmt.Sprintf("Switching to session: %s", s.Name))
		if err := a.tmuxClient.SwitchSession(s); err != nil {
			return fmt.Errorf("error switching session: %w", err)
		}
		return nil
	}

	if !s.Exists {
		a.debugMsg(fmt.Sprintf("Creating new session: %s", s.Name))
		if err := a.tmuxClient.NewSession(s, false); err != nil {
			return fmt.Errorf("error creating session: %w", err)
		}
	}
	a.debugMsg(fmt.Sprintf("Attaching to session: %s", s.Name))
	if err := a.tmuxClient.AttachSession(s); err != nil {
		return fmt.Errorf("error attaching to session: %w", err)
	}
	return nil
}

func (a *App) debugMsg(msg string) {
	if a.debug {
		fmt.Println(msg)
	}
}

func (a *App) handleBuiltinCommand(input string) bool {
	switch input {
	case "ls", "list":
		a.printSessionList(true)
		return true
	case "ls-all", "list-all":
		a.printSessionList(false)
		return true
	}
	return false
}

func (a *App) printSessionList(onlyExisting bool) {
	for _, s := range a.sessionFinder.List(onlyExisting) {
		fmt.Println(formatSessionLine(s))
	}
}

func formatSessionLine(s *session.Session) string {
	line := s.Name
	if len(s.Aliases) > 0 {
		line += fmt.Sprintf(" (%s)", strings.Join(s.Aliases, ", "))
	}
	if s.Dir != "" {
		line += "  " + s.Dir
	}
	if s.Exists {
		line = "• " + line
	}
	return line
}

func printStatusLine(name, status string) {
	dots := strings.Repeat(".", 12-len(name))
	fmt.Printf("%s%s %s\n", name, dots, status)
}

func filterSessions(sessions []*session.Session, query string) []*session.Session {
	if query == "" {
		return sessions
	}
	query = strings.ToLower(query)
	var matches []*session.Session
	for _, s := range sessions {
		if strings.HasPrefix(strings.ToLower(s.Name), query) {
			matches = append(matches, s)
			continue
		}
		for _, alias := range s.Aliases {
			if strings.HasPrefix(strings.ToLower(alias), query) {
				matches = append(matches, s)
				break
			}
		}
	}
	return matches
}
