package store

import (
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"netcatty/internal/domain"
)

type sshConfigTarget struct {
	declared     bool
	values       map[string]string
	identities   []string
	proxyCommand bool
	issue        string
}

type sshConfigResolver struct {
	lines []sshDirective
	cache map[string]*sshConfigTarget
}

func (r *sshConfigResolver) evaluate(alias string) *sshConfigTarget {
	if r.cache == nil {
		r.cache = make(map[string]*sshConfigTarget)
	}
	if cached := r.cache[alias]; cached != nil {
		return cached
	}
	target := &sshConfigTarget{values: make(map[string]string)}
	target.apply(r.lines, alias)
	r.cache[alias] = target
	return target
}

func (t *sshConfigTarget) apply(lines []sshDirective, alias string) {
	active, uncertain := true, false
	setIssue := func(issue string) {
		if t.issue == "" {
			t.issue = issue
		}
	}
	for _, d := range lines {
		switch d.name {
		case "host":
			active, uncertain = matchesSSHConfigHost(d.args, alias), false
			if active {
				for _, pattern := range d.args {
					t.declared = t.declared || pattern == alias
				}
			}
		case "match":
			active, uncertain = t.match(d.args, alias)
		case "include":
			switch {
			case uncertain:
				setIssue("A Match block may change this connection. Make its settings explicit before importing.")
			case active && d.issue != "":
				setIssue(d.issue)
			case active:
				for _, lines := range d.includes {
					t.apply(lines, alias)
				}
			}
		case "identityfile":
			if active && len(d.args) == 1 && !strings.EqualFold(d.args[0], "none") && !slices.Contains(t.identities, d.args[0]) {
				t.identities = append(t.identities, d.args[0])
			}
		case "hostname", "user", "port", "proxyjump", "proxycommand", "canonicalizehostname", "refuseconnection":
			key := d.name
			if key == "proxyjump" || key == "proxycommand" {
				key = "proxy"
			}
			if _, set := t.values[key]; set {
				continue
			}
			if uncertain {
				setIssue("A Match block may change this connection. Make its settings explicit before importing.")
			} else if active {
				if (len(d.args) != 1 || d.args[0] == "") && d.name != "proxycommand" {
					setIssue("This host has invalid SSH connection settings.")
				}
				t.values[key] = d.args[0]
				if key == "proxy" {
					t.proxyCommand = d.proxyCommand
				}
			}
		}
	}
}

func (t *sshConfigTarget) match(args []string, alias string) (active, uncertain bool) {
	if len(args) == 1 && strings.EqualFold(args[0], "all") {
		return true, false
	}
	for i := 0; i < len(args); {
		criterion, patterns, inline := strings.Cut(args[i], "=")
		criterion = strings.ToLower(criterion)
		i++
		switch strings.TrimPrefix(criterion, "!") {
		case "canonical", "final":
			uncertain = true
			continue
		}
		if !inline && i == len(args) {
			return false, true
		}
		if !inline {
			patterns = args[i]
			i++
		}
		name := alias
		switch strings.TrimPrefix(criterion, "!") {
		case "host":
			if hostname, ok := t.values["hostname"]; ok {
				name = sshConfigHostname(hostname, alias)
			}
			name, patterns = strings.ToLower(name), strings.ToLower(patterns)
		case "originalhost":
			name, patterns = strings.ToLower(name), strings.ToLower(patterns)
		default:
			uncertain = true
			continue
		}
		if matchesSSHConfigHost(strings.Split(patterns, ","), name) == strings.HasPrefix(criterion, "!") {
			return false, false
		}
	}
	return !uncertain, uncertain
}

func sshConfigHostname(value, alias string) string {
	value = strings.NewReplacer("%h", strings.ToLower(alias), "%%", "%").Replace(value)
	if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		inner := value[1 : len(value)-1]
		if ip, err := netip.ParseAddr(inner); err == nil && ip.Is6() {
			return inner
		}
	}
	return value
}

func validSSHConfigHost(host string) bool {
	if host == "" || len(host) > 253 || strings.HasPrefix(host, "-") {
		return false
	}
	if strings.Contains(host, ":") {
		addr, err := netip.ParseAddr(host)
		return err == nil && addr.Is6()
	}
	return strings.IndexFunc(host, func(r rune) bool {
		return r != '-' && r != '.' && r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) == -1
}

func matchesSSHConfigHost(patterns []string, alias string) bool {
	matched := false
	for _, p := range patterns {
		positive := !strings.HasPrefix(p, "!")
		if sshWildcard(strings.TrimPrefix(p, "!"), alias) {
			if !positive {
				return false
			}
			matched = true
		}
	}
	return matched
}

func sshWildcard(pattern, value string) bool {
	// Only * and ? are wildcards in an OpenSSH Host pattern.
	i, j, retry := 0, 0, 0
	star := -1
	for i < len(value) {
		switch {
		case j < len(pattern) && pattern[j] == '*':
			star, retry = j, i
			j++
		case j < len(pattern) && (pattern[j] == '?' || pattern[j] == value[i]):
			i++
			j++
		case star != -1:
			retry++
			i, j = retry, star+1
		default:
			return false
		}
	}
	return strings.Trim(pattern[j:], "*") == ""
}

type sshJumpSpec struct {
	alias, user, port string
}

func parseSSHJump(arg string) (sshJumpSpec, bool) {
	var spec sshJumpSpec
	if strings.HasPrefix(arg, "ssh://") {
		u, err := url.Parse(arg)
		if err != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return spec, false
		}
		spec.alias, spec.port = u.Hostname(), u.Port()
		if u.User != nil {
			spec.user = u.User.Username()
			if _, hasPassword := u.User.Password(); hasPassword || spec.user == "" {
				return spec, false
			}
		}
		return spec, validSSHConfigHost(spec.alias)
	}
	if user, rest, ok := strings.Cut(arg, "@"); ok {
		if user == "" {
			return spec, false
		}
		spec.user, arg = user, rest
	}
	if bracket, ok := strings.CutPrefix(arg, "["); ok {
		host, rest, ok := strings.Cut(bracket, "]")
		if !ok {
			return spec, false
		}
		spec.alias = host
		if rest != "" {
			spec.port, ok = strings.CutPrefix(rest, ":")
			if !ok || spec.port == "" {
				return spec, false
			}
		}
	} else if strings.Count(arg, ":") == 1 {
		spec.alias, spec.port, _ = strings.Cut(arg, ":")
		if spec.port == "" {
			return spec, false
		}
	} else {
		spec.alias = arg
	}
	return spec, validSSHConfigHost(spec.alias)
}

func (r *sshConfigResolver) route(spec sshJumpSpec, explicitPrefix bool, defaultUser string, visiting []string) ([]domain.SSHConfigHop, string) {
	const invalid = "This host has invalid SSH connection settings."
	const badJump = "The ProxyJump route is invalid or contains a cycle."
	alias := spec.alias
	if len(visiting) >= sshConfigDepth || slices.Contains(visiting, alias) {
		return nil, badJump
	}
	target := r.evaluate(spec.alias)
	if target.issue != "" {
		return nil, target.issue
	}
	if canonical := strings.ToLower(target.values["canonicalizehostname"]); canonical != "" && canonical != "no" {
		return nil, "This host uses CanonicalizeHostname, which the importer cannot resolve."
	}
	if refusal := strings.ToLower(target.values["refuseconnection"]); refusal != "" && refusal != "no" {
		return nil, "The SSH config does not allow connecting to this host."
	}
	host := domain.Host{Label: spec.alias, Hostname: spec.alias, Username: defaultUser, Port: 22, Protocol: domain.ProtocolSSH}
	if name, set := target.values["hostname"]; set {
		name = sshConfigHostname(name, alias)
		if !validSSHConfigHost(name) {
			return nil, invalid
		}
		host.Hostname = name
	}
	if user, set := target.values["user"]; set {
		host.Username = user
	}
	if spec.user != "" {
		host.Username = spec.user
	}
	if host.Username == "" {
		return nil, "This host needs an explicit User before import."
	}
	if strings.TrimSpace(host.Username) != host.Username ||
		strings.ContainsAny(host.Username, "$%") || strings.ContainsFunc(host.Username, unicode.IsControl) {
		return nil, invalid
	}
	port, set := target.values["port"]
	if spec.port != "" {
		port, set = spec.port, true
	}
	if set {
		value, err := strconv.Atoi(port)
		if err != nil || value < 1 || value > 65535 {
			return nil, invalid
		}
		host.Port = value
	}
	var route []domain.SSHConfigHop
	if !explicitPrefix {
		if target.proxyCommand {
			return nil, "This host needs a ProxyCommand, which cannot be imported."
		}
		if proxy := target.values["proxy"]; proxy != "" && !strings.EqualFold(proxy, "none") {
			parts := strings.Split(proxy, ",")
			if len(parts) >= sshConfigDepth {
				return nil, badJump
			}
			path := append(slices.Clone(visiting), alias)
			for i, part := range parts {
				hop, ok := parseSSHJump(part)
				if !ok {
					return nil, badJump
				}
				hops, issue := r.route(hop, i > 0, defaultUser, path)
				if issue != "" {
					return nil, issue
				}
				for _, h := range hops {
					path = append(path, h.Host.Label)
				}
				route = append(route, hops...)
				if len(route)+len(visiting) >= sshConfigDepth {
					return nil, badJump
				}
			}
		}
	}
	return append(route, domain.SSHConfigHop{Host: host, IdentityFiles: target.identities}), ""
}
