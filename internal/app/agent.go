package app

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"netcatty/internal/ai"
	"netcatty/internal/domain"
)

const maxAgentRounds = 6

var agentTools = []ai.Tool{
	{Type: "function", Function: ai.ToolFunction{
		Name:        "terminal.read",
		Description: "Read the most recent output of the active terminal.",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
	}},
	{Type: "function", Function: ai.ToolFunction{
		Name:        "terminal.send",
		Description: "Send text to the active terminal. Enter is pressed unless sendEnter is false.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text":      map[string]any{"type": "string"},
				"sendEnter": map[string]any{"type": "boolean"},
			},
			"required": []string{"text"},
		},
	}},
	{Type: "function", Function: ai.ToolFunction{
		Name:        "hosts.list",
		Description: "List saved hosts with IDs and addresses.",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
	}},
	{Type: "function", Function: ai.ToolFunction{
		Name:        "sftp.list",
		Description: "List the open SFTP directory or a given remote directory.",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": map[string]any{"type": "string"}},
		},
	}},
}

// AIOpen reports whether the agent panel is visible.
func (a *App) AIOpen() bool {
	a.aiMu.Lock()
	defer a.aiMu.Unlock()
	return a.aiOpen
}

// ToggleAI shows or hides the agent panel.
func (a *App) ToggleAI() {
	a.aiMu.Lock()
	a.aiOpen = !a.aiOpen
	a.aiMu.Unlock()
	a.refresh()
}

// AIMessages returns a copy of the conversation.
func (a *App) AIMessages() []ai.Message {
	a.aiMu.Lock()
	defer a.aiMu.Unlock()
	return append([]ai.Message(nil), a.aiMessages...)
}

// AIRunning reports whether a turn is in progress.
func (a *App) AIRunning() bool {
	a.aiMu.Lock()
	defer a.aiMu.Unlock()
	return a.aiRunning
}

// SendAIPrompt starts an agent turn from the composer.
func (a *App) SendAIPrompt() {
	prompt := strings.TrimSpace(a.aiPrompt)
	if prompt == "" || a.AIRunning() {
		return
	}
	a.aiMu.Lock()
	a.aiPrompt = ""
	a.aiRunning = true
	a.aiMessages = append(a.aiMessages, ai.Message{Role: "user", Content: prompt})
	stop := make(chan struct{})
	a.aiStop = stop
	a.aiMu.Unlock()
	a.refresh()
	go a.runAgentTurn(stop)
}

// StopAIAgent cancels the current turn.
func (a *App) StopAIAgent() {
	a.aiMu.Lock()
	if a.aiStop != nil {
		close(a.aiStop)
		a.aiStop = nil
	}
	a.aiRunning = false
	a.aiMu.Unlock()
	a.refresh()
}

func (a *App) runAgentTurn(stop chan struct{}) {
	defer func() {
		a.aiMu.Lock()
		a.aiRunning = false
		a.aiMu.Unlock()
		a.refresh()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()

	a.stateMu.Lock()
	client := &ai.Client{APIKey: a.Settings.AIAPIKey, BaseURL: a.Settings.AIBaseURL, Model: a.Settings.AIModel}
	a.stateMu.Unlock()
	for round := 0; round < maxAgentRounds; round++ {
		messages := a.agentMessages()
		a.appendAIMessage(ai.Message{Role: "assistant"})
		message, err := client.Stream(ctx, messages, agentTools, a.appendAIDelta)
		if err != nil {
			a.finishAIMessage(ai.Message{})
			if ctx.Err() != nil {
				a.appendAIMessage(ai.Message{Role: "assistant", Content: a.T("Stopped.")})
			} else {
				a.appendAIMessage(ai.Message{Role: "assistant", Content: a.T("Error: %s", err.Error())})
			}
			return
		}
		a.finishAIMessage(message)
		if len(message.ToolCalls) == 0 {
			return
		}
		for _, call := range message.ToolCalls {
			result := a.executeAgentTool(call)
			a.appendAIMessage(ai.Message{Role: "tool", ToolCallID: call.ID, Content: result})
		}
	}
	a.appendAIMessage(ai.Message{Role: "assistant", Content: a.T("Stopped after the tool round limit.")})
}

func (a *App) agentMessages() []ai.Message {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	a.aiMu.Lock()
	history := append([]ai.Message(nil), a.aiMessages...)
	a.aiMu.Unlock()
	system := ai.Message{Role: "system", Content: `You are Netcatty's SSH workspace agent.
Use tools to inspect hosts, the active terminal and SFTP. Explain risky commands before sending them.
Never invent terminal output. Keep answers short and concrete.`}
	if context := a.agentContext(); context != "" {
		system.Content += "\nCurrent context:\n" + context
	}
	return append([]ai.Message{system}, history...)
}

func (a *App) agentContext() string {
	var builder strings.Builder
	if host, ok := a.activeHost(); ok {
		builder.WriteString("Active host: " + host.Label + " (" + host.Address() + ")\n")
	}
	if a.sftpOpen {
		builder.WriteString("SFTP directory: " + a.sftpPath + "\n")
	}
	return builder.String()
}

func (a *App) activeHost() (domain.Host, bool) {
	session, ok := a.activeSession()
	if !ok {
		return domain.Host{}, false
	}
	for _, host := range a.Hosts {
		if host.ID == session.HostID {
			return host, true
		}
	}
	return domain.Host{}, false
}

func (a *App) appendAIMessage(message ai.Message) {
	a.aiMu.Lock()
	a.aiMessages = append(a.aiMessages, message)
	if len(a.aiMessages) > 80 {
		a.aiMessages = a.aiMessages[len(a.aiMessages)-80:]
	}
	a.aiMu.Unlock()
	a.refresh()
}

func (a *App) appendAIDelta(delta string) {
	a.aiMu.Lock()
	if len(a.aiMessages) > 0 {
		last := &a.aiMessages[len(a.aiMessages)-1]
		if last.Role == "assistant" {
			last.Content += delta
		}
	}
	a.aiMu.Unlock()
	a.refresh()
}

func (a *App) finishAIMessage(message ai.Message) {
	a.aiMu.Lock()
	if len(a.aiMessages) > 0 {
		last := &a.aiMessages[len(a.aiMessages)-1]
		if last.Role == "assistant" {
			if message.Content != "" && last.Content == "" {
				last.Content = message.Content
			}
			last.ToolCalls = message.ToolCalls
		}
	}
	a.aiMu.Unlock()
	a.refresh()
}

func (a *App) executeAgentTool(call ai.ToolCall) string {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	args, err := ai.ParseArguments(call)
	if err != nil {
		return "invalid arguments: " + err.Error()
	}
	switch call.Function.Name {
	case "terminal.read":
		term := a.terminals[a.Active]
		if term == nil {
			return "no active terminal"
		}
		history := term.History()
		if len(history) > 6000 {
			history = history[len(history)-6000:]
		}
		return string(history)
	case "terminal.send":
		term := a.terminals[a.Active]
		if term == nil {
			return "no active terminal"
		}
		text, _ := args["text"].(string)
		if a.Settings.AIWriteApproval {
			result, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:  a.Window,
				Type:    mygo.MessageQuestion,
				Title:   a.T("AI wants to send terminal input"),
				Message: text,
				Buttons: []string{a.T("Send"), a.T("Cancel")},
			})
			if err != nil || result.Button != 0 {
				return "canceled by user"
			}
		}
		sendEnter := true
		if value, ok := args["sendEnter"].(bool); ok {
			sendEnter = value
		}
		if sendEnter {
			text += "\r"
		}
		term.Send([]byte(text))
		return "sent"
	case "hosts.list":
		type item struct {
			ID      string `json:"id"`
			Label   string `json:"label"`
			Address string `json:"address"`
		}
		var out []item
		for _, host := range a.Hosts {
			out = append(out, item{ID: host.ID, Label: host.Label, Address: host.Address()})
		}
		data, _ := json.Marshal(out)
		return string(data)
	case "sftp.list":
		if a.sftpClient == nil {
			return "SFTP is not open"
		}
		dir, _ := args["path"].(string)
		if dir == "" {
			dir = a.sftpPath
		}
		entries, err := a.sftpClient.List(dir)
		if err != nil {
			return err.Error()
		}
		var lines []string
		for i, entry := range entries {
			if i >= 200 {
				lines = append(lines, "...")
				break
			}
			name := entry.Name
			if entry.Dir {
				name += "/"
			}
			lines = append(lines, path.Join(dir, name))
		}
		return strings.Join(lines, "\n")
	default:
		return fmt.Sprintf("unknown tool %q", call.Function.Name)
	}
}
