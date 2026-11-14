package maintenance

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Event is the subset of a GitHub webhook consumed by repository automation.
type Event struct {
	Issue struct {
		Title  string `json:"title"`
		Body   string `json:"body"`
		State  string `json:"state"`
		User   User   `json:"user"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	} `json:"issue"`
	Comment struct {
		Body              string `json:"body"`
		AuthorAssociation string `json:"author_association"`
		User              User   `json:"user"`
	} `json:"comment"`
}

type User struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

type IssueFormatResult struct {
	Errors  []string `json:"errors"`
	Recover bool     `json:"recover"`
	Reopen  bool     `json:"reopen"`
}

var issueTitle = regexp.MustCompile(`^\[(Bug|Feature|Other)\]\s+(.+)$`)
var sectionHeading = regexp.MustCompile(`(?m)^###\s+(.+?)\s*$`)

// ValidateIssue follows the checked-in issue forms. Optional logs are excluded.
func ValidateIssue(event Event) IssueFormatResult {
	result := IssueFormatResult{Errors: []string{}}
	title := issueTitle.FindStringSubmatch(strings.TrimSpace(event.Issue.Title))
	if len(title) == 0 || utf8.RuneCountInString(strings.TrimSpace(title[2])) < 4 {
		result.Errors = append(result.Errors, "Use [Bug], [Feature] or [Other] followed by a summary of at least four characters.")
	}
	var required []string
	if len(title) > 0 {
		switch title[1] {
		case "Bug":
			required = []string{"Operating system", "Netcatty version", "How did you install Netcatty?", "Affected area", "Can you reproduce it?", "Steps to reproduce", "Expected behavior", "Actual behavior", "Before submitting"}
		case "Feature":
			required = []string{"Problem / pain point", "Proposed solution", "Alternatives considered", "Related area", "How important is this to you?", "Before submitting"}
		default:
			if strings.TrimSpace(event.Issue.Body) == "" {
				result.Errors = append(result.Errors, "Describe your request in the issue body.")
			}
		}
	}
	headings := sectionHeading.FindAllStringSubmatchIndex(event.Issue.Body, -1)
	sections := map[string]string{}
	for i, heading := range headings {
		end := len(event.Issue.Body)
		if i+1 < len(headings) {
			end = headings[i+1][0]
		}
		sections[event.Issue.Body[heading[2]:heading[3]]] = strings.TrimSpace(event.Issue.Body[heading[1]:end])
	}
	for _, name := range required {
		value := sections[name]
		if value == "" || value == "_No response_" {
			result.Errors = append(result.Errors, "Complete the required field: "+name+".")
		} else if name == "Before submitting" && (strings.Contains(value, "- [ ]") || !strings.Contains(strings.ToLower(value), "- [x]")) {
			result.Errors = append(result.Errors, "Confirm every item in Before submitting.")
		}
	}
	for _, label := range event.Issue.Labels {
		if label.Name == "invalid-format" && len(result.Errors) == 0 {
			result.Recover = true
			result.Reopen = event.Issue.State == "closed"
		}
	}
	return result
}

type SpamResult struct {
	Spam        bool     `json:"spam"`
	MatchedURLs []string `json:"matchedUrls"`
	Reason      string   `json:"reason,omitempty"`
}

var commentURL = regexp.MustCompile(`https?://[^\s<>\x60]+`)
var downloadLure = regexp.MustCompile(`(?i)(password\s*[:：]|extract\s+(?:the\s+)?(?:archive|zip)|download\s+(?:the\s+)?(?:fix|patch|archive)|(?:fix|solution)\s+(?:is\s+)?(?:here|attached)|解压密码)`)

// DetectSpam only flags an unsolicited download lure on a known file host.
// Normal bug reports, issue-author followups and project members are preserved.
func DetectSpam(event Event) SpamResult {
	result := SpamResult{MatchedURLs: []string{}}
	comment := event.Comment
	switch comment.AuthorAssociation {
	case "OWNER", "MEMBER", "COLLABORATOR":
		return result
	}
	if comment.User.Type == "Bot" || (comment.User.Login != "" && strings.EqualFold(comment.User.Login, event.Issue.User.Login)) {
		return result
	}
	if !downloadLure.MatchString(comment.Body) {
		return result
	}
	for _, raw := range commentURL.FindAllString(comment.Body, -1) {
		raw = strings.TrimRight(raw, ").,;!]")
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		host := strings.ToLower(u.Hostname())
		for _, risky := range []string{"mediafire.com", "mega.nz", "meganz.io", "gofile.io", "workupload.com", "anonfiles.com", "pixeldrain.com"} {
			if host == risky || strings.HasSuffix(host, "."+risky) {
				result.MatchedURLs = append(result.MatchedURLs, raw)
				break
			}
		}
	}
	result.Spam = len(result.MatchedURLs) > 0
	if result.Spam {
		result.Reason = "Unsolicited download instructions on a file-sharing host."
	}
	return result
}
