package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/terminalhints"
)

func TestLocalBashTerminalHints(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not available")
	}
	dir := t.TempDir()
	rc := filepath.Join(dir, "bashrc")
	startup := "PS1='netdog-test$ '\n" +
		"PROMPT_COMMAND=('printf \"prior-status:%d\\n\" \"$?\"')\n" + terminalhints.Setup("bash")
	if err := os.WriteFile(rc, []byte(startup), 0o600); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "shell")
	if err := os.WriteFile(shim, []byte("#!/bin/sh\nexec \"$NETDOG_TEST_BASH\" --noprofile --rcfile \"$NETDOG_TEST_RC\" -i\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", shim)
	t.Setenv("NETDOG_TEST_BASH", bash)
	t.Setenv("NETDOG_TEST_RC", rc)
	a := New()
	defer a.CloseAll()
	a.Settings.Language = domain.LanguageEnglish
	a.OpenHost(domain.Host{ID: "local", Label: "Local Bash", Protocol: domain.ProtocolLocal})
	tester := ui.NewTester(a.View, 980, 700)
	id := a.Active
	highlight := a.terminalHighlights[id]
	if highlight == nil {
		t.Fatalf("failed to open local terminal: %+v", a.Sessions)
	}
	waitSSHState(t, a, func() bool { return highlight.output.State().AtPrompt })
	term := a.terminals[id]
	folder := filepath.Join(dir, "文档 #100%")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	term.Send([]byte("cd '" + strings.ReplaceAll(folder, "'", "'\\''") + "' && printf 'ER%s disk check\\n' ROR; (exit 19)\r"))
	waitSSHState(t, a, func() bool {
		state := highlight.output.State()
		return state.AtPrompt && state.Command.HasExitCode && state.Command.ExitCode == 19 &&
			strings.Contains(term.Text(), "prior-status:19") && term.Dir() == folder
	})
	waitSSHState(t, a, func() bool { return len(highlight.output.State().Logs) > 0 })
	tester.Frame()
	if !tester.HasText("Exit code 19") || !tester.HasText("ERROR disk check") {
		t.Fatalf("local Bash markers or logs did not reach the hints view: %v", tester.Texts())
	}
}
