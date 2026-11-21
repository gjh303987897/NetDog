package gitstatus

import (
	"fmt"
	"strings"

	"netcatty/sdk/plugin"
)

func Call(method string, params map[string]any) (any, error) {
	if method == "view.get" {
		return plugin.Node{Type: "text", Text: "git status"}, nil
	}
	if method != "terminal.snapshot" {
		return nil, fmt.Errorf("unsupported method %q", method)
	}
	snapshot, _ := params["text"].(string)
	command, output, complete := plugin.CompletedTerminalCommand(snapshot)
	args := strings.Fields(command)
	if !complete || len(args) < 2 || args[0] != "git" || args[1] != "status" {
		return nil, nil
	}
	short := false
	for _, option := range args[2:] {
		switch option {
		case "-s", "-sb", "-bs", "--short", "--porcelain", "--porcelain=v1":
			short = true
		case "-b", "--branch", "--untracked-files=no", "--untracked-files=normal", "--untracked-files=all", "-uno", "-unormal", "-uall":
		default:
			return nil, nil
		}
	}
	var result status
	if short {
		complete = result.readShort(output)
	} else {
		complete = result.readLong(output)
		if !complete && output != "" {
			// status.short can select short format even without a flag.
			result = status{}
			complete = result.readShort(output)
		}
	}
	if !complete {
		return nil, nil
	}
	return plugin.NewTerminalLens(snapshot, result.view(params["locale"] == "zh-Hans")), nil
}

const (
	staged = iota
	unstaged
	untracked
	conflicts
)

type status struct {
	branch string
	groups [4][]string
}

func (s *status) readShort(output string) bool {
	for line := range strings.Lines(output) {
		line = strings.TrimSuffix(line, "\n")
		if value, ok := strings.CutPrefix(line, "## "); ok && s.branch == "" && value != "" {
			s.branch = value
			continue
		}
		if len(line) < 4 || line[2] != ' ' || strings.TrimSpace(line[3:]) == "" {
			return false
		}
		code, file := line[:2], line[3:]
		switch code {
		case "??":
			s.groups[untracked] = append(s.groups[untracked], file)
		case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
			s.groups[conflicts] = append(s.groups[conflicts], code+"  "+file)
		default:
			if code == "  " || !strings.ContainsRune(" MTADRCU", rune(code[0])) ||
				!strings.ContainsRune(" MTADRCU?m", rune(code[1])) {
				return false
			}
			if code[0] != ' ' {
				s.groups[staged] = append(s.groups[staged], code[:1]+"  "+file)
			}
			if code[1] != ' ' {
				s.groups[unstaged] = append(s.groups[unstaged], code[1:]+"  "+file)
			}
		}
	}
	return true
}

func (s *status) readLong(output string) bool {
	const unset = -1
	group, rows := unset, 0
	clean := false
	for raw := range strings.Lines(output) {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if raw[0] == ' ' || raw[0] == '\t' {
			// Git prints instructions at two spaces and entries at a tab.
			// The terminal may already have expanded the tab into spaces.
			if group != unset && (raw[0] == '\t' || strings.HasPrefix(raw, "    ")) {
				s.groups[group] = append(s.groups[group], line)
				rows++
			}
			continue
		}
		switch line {
		case "Changes to be committed:", "要提交的变更：":
			group = staged
		case "Changes not staged for commit:", "尚未暂存以备提交的变更：":
			group = unstaged
		case "Untracked files:", "未跟踪的文件:", "未跟踪的文件：":
			group = untracked
		case "Unmerged paths:", "未合并的路径：":
			group = conflicts
		case "nothing to commit, working tree clean", "无文件要提交，工作区干净":
			clean = true
		default:
			group = unset
			if strings.HasPrefix(line, "On branch ") || strings.HasPrefix(line, "位于分支 ") ||
				strings.HasPrefix(line, "HEAD detached ") || strings.HasPrefix(line, "头指针分离于 ") {
				s.branch = line
			}
		}
	}
	return rows > 0 || clean
}

func (s status) view(chinese bool) plugin.Node {
	labels := [4]string{"Staged", "Unstaged", "Untracked", "Conflicts"}
	empty, limited := "No changes listed.", "Showing the first 150 entries."
	if chinese {
		labels = [4]string{"已暂存", "未暂存", "未跟踪", "冲突"}
		empty, limited = "没有列出的改动。", "显示前 150 项。"
	}
	view := plugin.Node{Type: "column"}
	add := func(text string) {
		view.Children = append(view.Children, plugin.Node{Type: "text", Text: text})
	}
	if s.branch != "" {
		add(s.branch)
	}
	remaining, count := 150, 0
	for group, entries := range s.groups {
		count += len(entries)
		if len(entries) == 0 {
			continue
		}
		add(fmt.Sprintf("%s (%d)", labels[group], len(entries)))
		n := min(len(entries), remaining)
		for _, entry := range entries[:n] {
			add(entry)
		}
		remaining -= n
	}
	if count == 0 {
		add(empty)
	} else if count > 150 {
		add(limited)
	}
	return view
}
