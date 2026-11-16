package markdownpreview

import (
	"context"
	"strings"
	"testing"

	"netcatty/sdk/plugin"
)

func TestCompletedMarkdownCat(t *testing.T) {
	for _, tc := range []struct{ prompt, command, name string }{
		{"user@host:~$ ", "cat README.md", "README.md"},
		{"root@host:/srv# ", `cat "Deploy notes.MD"`, "Deploy notes.MD"},
		{"host% ", `cat docs/Deploy\ notes.markdown`, "Deploy notes.markdown"},
		{"❯ ", "cat -- './README.mdown'", "README.mdown"},
		{`PS C:\Users\me> `, `cat "C:\Users\me\README.md"`, "README.md"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			content := "# Title\n\n  indented **text**\n\n```sh\ncat test.txt\n```\n"
			text := tc.prompt + tc.command + "\n" + content + tc.prompt + "\n"
			result, err := New().Call(context.Background(), "terminal.snapshot", map[string]any{"text": text})
			got, ok := result.(*terminalPreview)
			if err != nil || !ok || got == nil || got.Name != tc.name || got.View.Text != content || got.Token == "" {
				t.Fatalf("completed cat: %#v %v", result, err)
			}
			again := previewCat(text)
			if again.Token != got.Token {
				t.Fatal("unchanged snapshot changed identity")
			}
			next := previewCat(strings.TrimSuffix(text, "\n") + tc.command + "\n" + content + tc.prompt + "\n")
			if next == nil || next.Token == got.Token {
				t.Fatal("a second identical cat needs a fresh identity")
			}
		})
	}
}

func TestCatStaysRawForUnsupportedOrIncompleteCommands(t *testing.T) {
	for _, command := range []string{
		"cat file.txt", "cat filemd", "cat md", "echo cat README.md", "cat -n README.md",
		"cat a.md b.md", "cat README.md | head", "cat README.md > output",
		"cat README.md; rm x", "cat $(echo README.md)", "cat *.md",
		"cat 'unclosed.md", "cat $FILE.md", "cat `echo README.md`", "cat",
	} {
		if got := previewCat("$ " + command + "\n# Title\n$ \n"); got != nil {
			t.Fatalf("unsupported command rendered: %q", command)
		}
	}
	for _, snapshot := range []string{
		"$ cat README.md\n", "$ cat README.md\n# Slow transfer\n",
		"$ cat README.md\n# Title\n$ echo next\n",
		"$ cat README.md\n# Title\n$ echo next\nraw\n$ \n",
		"$ cat README.md\ncat: README.md: No such file or directory\n$ \n",
		"PS C:\\> cat missing.md\nGet-Content: Cannot find path\nPS C:\\> \n",
		"$ cat README.md\n# Partial\nsome other prompt> \n",
		"$ cat README.md\n" + strings.Repeat("x", plugin.MaxText+1) + "\n$ \n",
		"$ cat README.md\n\xff\n$ \n",
	} {
		if got := previewCat(snapshot); got != nil {
			t.Fatalf("invalid/incomplete cat rendered: %.120q", snapshot)
		}
	}
}

func TestTerminalStylingAndMarkdownWhitespace(t *testing.T) {
	got := previewCat("\x1b]7;file://host/home/me\a\x1b[32m$ \x1b[0mcat README.md\r\n# Title\x1b[0m\r\n\r\n    code  \x1b[0m\r\n$ \x1b[0m\r\n")
	if got == nil || got.View.Text != "# Title\n\n    code  \n" {
		t.Fatalf("terminal styling corrupted Markdown: %#v", got)
	}
	empty := previewCat("$ cat empty.md\n$ \n")
	if empty == nil || empty.View.Text != "" {
		t.Fatalf("empty document: %#v", empty)
	}
	noNewline := previewCat("$ cat README.md\n# No final newline$ \n")
	if noNewline == nil || noNewline.View.Text != "# No final newline" {
		t.Fatalf("document without final newline: %#v", noNewline)
	}
	maximum := strings.Repeat("x", plugin.MaxText-1) + "\n"
	if got := previewCat("$ cat max.md\n" + maximum + "$ \n"); got == nil || got.View.Text != maximum {
		t.Fatal("maximum sized document rejected")
	}
}
