package maintenance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validBug() Event {
	var event Event
	event.Issue.Title = "[Bug] SSH connection fails"
	event.Issue.State = "open"
	for _, name := range []string{"Operating system", "Netcatty version", "How did you install Netcatty?", "Affected area", "Can you reproduce it?", "Steps to reproduce", "Expected behavior", "Actual behavior"} {
		event.Issue.Body += "### " + name + "\n\nTest value\n\n"
	}
	event.Issue.Body += "### Before submitting\n\n- [x] I searched existing issues\n- [x] I removed secrets"
	return event
}

func TestIssueForms(t *testing.T) {
	event := validBug()
	if got := ValidateIssue(event); len(got.Errors) != 0 || got.Recover {
		t.Fatalf("valid bug rejected: %+v", got)
	}
	for _, tc := range []struct {
		name   string
		change func(*Event)
	}{
		{"short summary", func(e *Event) { e.Issue.Title = "[Bug] x" }},
		{"missing prefix", func(e *Event) { e.Issue.Title = "SSH fails" }},
		{"empty field", func(e *Event) { e.Issue.Body = strings.ReplaceAll(e.Issue.Body, "Test value", "_No response_") }},
		{"unchecked confirmation", func(e *Event) { e.Issue.Body = strings.Replace(e.Issue.Body, "- [x]", "- [ ]", 1) }},
		{"wrong form", func(e *Event) { e.Issue.Title = "[Feature] Connection profiles" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := validBug()
			tc.change(&event)
			if got := ValidateIssue(event); len(got.Errors) == 0 {
				t.Fatal("invalid issue accepted")
			}
		})
	}
	event.Issue.Title = "[Other] 连接问题"
	event.Issue.Body = "A question about connections."
	if got := ValidateIssue(event); len(got.Errors) != 0 {
		t.Fatalf("Unicode summary rejected: %+v", got)
	}
}

func TestIssueRecoveryRequiresOurLabel(t *testing.T) {
	event := validBug()
	event.Issue.State = "closed"
	if got := ValidateIssue(event); got.Recover || got.Reopen {
		t.Fatal("manually closed issue would be reopened")
	}
	event.Issue.Labels = append(event.Issue.Labels, struct {
		Name string `json:"name"`
	}{"invalid-format"})
	if got := ValidateIssue(event); !got.Recover || !got.Reopen {
		t.Fatalf("corrected issue not recovered: %+v", got)
	}
	event.Issue.Title = "invalid"
	if got := ValidateIssue(event); got.Recover || got.Reopen {
		t.Fatal("invalid issue would be reopened")
	}
}

func TestIssueRequiredFieldsMatchTemplates(t *testing.T) {
	// Changes to either issue form must also be reflected in the validator.
	for file, prefix := range map[string]string{"bug_report.yml": "Bug", "feature_request.yml": "Feature"} {
		data, err := os.ReadFile(filepath.Join("..", "..", ".github", "ISSUE_TEMPLATE", file))
		if err != nil {
			t.Fatal(err)
		}
		var event Event
		event.Issue.Title = "[" + prefix + "] Test request"
		var label string
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if value, ok := strings.CutPrefix(line, "label: "); ok {
				label = value
			}
			if line == "required: true" && label != "" {
				event.Issue.Body += "### " + label + "\n\nTest value\n\n"
				label = ""
			}
		}
		// All checkbox options share the same section heading.
		event.Issue.Body = strings.ReplaceAll(event.Issue.Body, "### Before submitting\n\nTest value", "### Before submitting\n\n- [x] Confirmed")
		if got := ValidateIssue(event); len(got.Errors) != 0 {
			t.Fatalf("%s: %+v", file, got.Errors)
		}
	}
}

func TestSpamFilter(t *testing.T) {
	for _, tc := range []struct {
		body, association, author, issueAuthor string
		spam                                   bool
	}{
		{"Download the fix https://www.mediafire.com/file/patch.zip password: 1234", "NONE", "stranger", "reporter", true},
		{"Fix is here https://gofile.io/d/example", "NONE", "stranger", "reporter", true},
		{"Download the fix https://mediafire.com/patch.zip", "MEMBER", "maintainer", "reporter", false},
		{"Download the fix https://mediafire.com/patch.zip", "NONE", "reporter", "reporter", false},
		{"My logs: https://mediafire.com/logs.txt", "NONE", "stranger", "reporter", false},
		{"Download the fix https://github.com/binaricat/Netcatty/releases", "NONE", "stranger", "reporter", false},
		{"Download the fix https://mediafire.com.example.org/fix.zip", "NONE", "stranger", "reporter", false},
	} {
		var event Event
		event.Comment.Body, event.Comment.AuthorAssociation = tc.body, tc.association
		event.Comment.User.Login, event.Issue.User.Login = tc.author, tc.issueAuthor
		if got := DetectSpam(event); got.Spam != tc.spam {
			t.Errorf("%q: %+v", tc.body, got)
		}
	}
}
