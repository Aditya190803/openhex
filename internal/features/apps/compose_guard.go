package apps

import (
	"fmt"
	"path"
	"strings"
)

// The Custom Compose guard: which folders of the NAS itself a pasted Compose
// file may not bind-mount into a container.
//
// OpenHex has no YAML library, so this reads the file line by line, keeping
// track of which key each line sits under. It looks at the host side of:
//   - short volume entries under a "volumes:" list ("/host:/in/container"),
//     in block style ("- /a:/b") and flow style ("volumes: [/a:/b]");
//   - "source:", "device:" and "file:" values (long volume syntax, a local
//     volume driver's bind "device", and configs or secrets read from a file),
//     in block style and in flow mappings ("{type: bind, source: /a}").
// ${NAME:-default} is read as its default. A Compose file is still
// root-equivalent on the NAS (privileged: true, devices, the Docker socket),
// exactly as in TrueNAS's own Custom App screen; this guard only stops a
// container from being pointed at TrueNAS's own system folders by mistake.
// It cannot see through a symbolic link that a shared folder holds.

// composeSystemPaths are TrueNAS's own folders. A bind source equal to one of
// them, or inside one, is refused.
var composeSystemPaths = []string{
	"/mnt/.ix-apps", // TrueNAS's apps dataset: every app's config and secrets
	"/etc", "/boot", "/root", "/home", "/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32",
	"/var", "/run", "/proc", "/sys",
	"/data",  // TrueNAS's settings database and secret seed
	"/conf",  // TrueNAS's base configuration
	"/audit", // TrueNAS's audit logs
}

// composeWholePaths are refused only as themselves, because a mount of them
// takes in TrueNAS's folders (/mnt holds /mnt/.ix-apps; /dev every disk).
// Single devices such as /dev/dri stay allowed.
var composeWholePaths = []string{"/", "/mnt", "/dev"}

// composeAllowed are files inside the system folders that apps commonly and
// knowingly use. The Docker socket gives a container control of Docker
// (Portainer, Dockge and Watchtower need it); TrueNAS's own catalog mounts it
// for those apps too.
var composeAllowed = []string{"/var/run/docker.sock", "/run/docker.sock"}

// composeHostPathProblem returns why a Compose file may not be used, or "".
func composeHostPathProblem(s string) string {
	type level struct {
		indent int
		key    string
	}
	var stack []level
	var flow strings.Builder // a flow collection that spans lines
	flowKey, flowDepth := "", 0

	for _, raw := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(stripYAMLComment(raw), " ")
		content := strings.TrimLeft(line, " ")
		if content == "" || content == "---" || content == "..." {
			continue
		}
		indent := len(line) - len(content)

		if flowDepth > 0 { // inside [ ... ] or { ... } over several lines
			flow.WriteString(" " + content)
			flowDepth += bracketDepth(content)
			if flowDepth <= 0 {
				if p := checkFlow(flowKey, flow.String()); p != "" {
					return p
				}
				flow.Reset()
				flowDepth = 0
			}
			continue
		}

		parent := func(i int, item bool) string {
			for len(stack) > 0 && (stack[len(stack)-1].indent > i || (!item && stack[len(stack)-1].indent == i)) {
				stack = stack[:len(stack)-1]
			}
			if len(stack) == 0 {
				return ""
			}
			return stack[len(stack)-1].key
		}

		item := false
		for content == "-" || strings.HasPrefix(content, "- ") {
			item = true
			rest := strings.TrimLeft(strings.TrimPrefix(content, "-"), " ")
			indent += len(content) - len(rest)
			content = rest
		}
		if item {
			// indent is now where the item's own content starts.
			owner := parent(indent-1, true)
			if content == "" {
				continue
			}
			if key, val, ok := yamlKey(content); ok {
				stack = append(stack, level{indent, key})
				if p := checkValue(key, val); p != "" {
					return p
				}
				if d := bracketDepth(val); d > 0 {
					flowKey, flowDepth = key, d
					flow.WriteString(val)
				}
				continue
			}
			if strings.HasPrefix(content, "{") || strings.HasPrefix(content, "[") {
				if d := bracketDepth(content); d > 0 {
					flowKey, flowDepth = owner, d
					flow.WriteString(content)
					continue
				}
				if p := checkFlow(owner, content); p != "" {
					return p
				}
				continue
			}
			if owner == "volumes" {
				if p := checkShortVolume(content); p != "" {
					return p
				}
			}
			continue
		}

		key, val, ok := yamlKey(content)
		if !ok {
			continue
		}
		parent(indent, false)
		stack = append(stack, level{indent, key})
		if p := checkValue(key, val); p != "" {
			return p
		}
		if d := bracketDepth(val); d > 0 {
			flowKey, flowDepth = key, d
			flow.WriteString(val)
		}
	}
	if flowDepth > 0 {
		return checkFlow(flowKey, flow.String())
	}
	return ""
}

// checkValue looks at "key: value" when the value is on the same line.
func checkValue(key, val string) string {
	switch {
	case val == "":
		return ""
	case strings.HasPrefix(val, "[") || strings.HasPrefix(val, "{"):
		if bracketDepth(val) > 0 {
			return "" // continues on the next lines
		}
		return checkFlow(key, val)
	case key == "source" || key == "device" || key == "file":
		return checkHostPath(unquote(val))
	}
	return ""
}

// checkFlow looks inside a flow collection: [a, b] or {k: v, ...}. key is the
// key that holds it.
func checkFlow(key, v string) string {
	v = strings.TrimSpace(v)
	if len(v) < 2 {
		return ""
	}
	inner := v[1 : len(v)-1]
	mapping := v[0] == '{'
	for _, part := range splitFlow(inner) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "{") || strings.HasPrefix(part, "[") {
			if p := checkFlow(key, part); p != "" {
				return p
			}
			continue
		}
		if k, val, ok := yamlKey(part); ok && (mapping || !strings.HasPrefix(unquote(part), "/")) {
			if p := checkValue(k, val); p != "" {
				return p
			}
			continue
		}
		if !mapping && key == "volumes" {
			if p := checkShortVolume(part); p != "" {
				return p
			}
		}
	}
	return ""
}

// checkShortVolume checks "host:container[:mode]". An entry with no colon is
// a volume inside the container only, and a name before the colon is a
// named volume; neither is a folder of the NAS.
func checkShortVolume(v string) string {
	v = expandDefaults(unquote(v))
	i := strings.Index(v, ":")
	if i < 0 {
		return ""
	}
	return checkHostPath(v[:i])
}

func checkHostPath(p string) string {
	p = strings.TrimSpace(expandDefaults(p))
	if strings.HasPrefix(p, "~") {
		return "Apps cannot use home folders on the NAS itself. Use one of your shared folders under /mnt instead."
	}
	if !strings.HasPrefix(p, "/") {
		return "" // a named volume, or a folder next to the Compose file
	}
	clean := path.Clean(p)
	for _, a := range composeAllowed {
		if clean == a {
			return ""
		}
	}
	low := strings.ToLower(clean)
	if strings.Contains(low, "/.ix-apps") || strings.Contains(low, "/ix-apps") || strings.Contains(low, "ix-applications") {
		return "Apps cannot use TrueNAS's own ix-apps folder. Use one of your shared folders instead."
	}
	for _, w := range composeWholePaths {
		if clean == w {
			return fmt.Sprintf("Apps cannot use all of %s on the NAS: it holds TrueNAS's own folders. Use one of your shared folders under /mnt instead.", clean)
		}
	}
	for _, sys := range composeSystemPaths {
		if clean == sys || strings.HasPrefix(clean, sys+"/") {
			return fmt.Sprintf("Apps cannot use %s on the NAS itself: it belongs to TrueNAS. Use one of your shared folders under /mnt instead.", clean)
		}
	}
	return ""
}

// expandDefaults replaces ${NAME:-default} and ${NAME-default} with their
// default. ${NAME} with no default is left alone.
func expandDefaults(v string) string {
	for n := 0; n < 10; n++ {
		i := strings.Index(v, "${")
		if i < 0 {
			return v
		}
		j := strings.Index(v[i:], "}")
		if j < 0 {
			return v
		}
		body := v[i+2 : i+j]
		def, ok := "", false
		if k := strings.Index(body, ":-"); k >= 0 {
			def, ok = body[k+2:], true
		} else if k := strings.Index(body, "-"); k >= 0 {
			def, ok = body[k+1:], true
		}
		if !ok {
			return v
		}
		v = v[:i] + def + v[i+j+1:]
	}
	return v
}

// yamlKey splits "key: value" (the key may be quoted). It does not take a
// value that only contains a colon, such as /a:/b.
func yamlKey(s string) (key, val string, ok bool) {
	k := ""
	rest := ""
	switch {
	case strings.HasPrefix(s, `"`) || strings.HasPrefix(s, `'`):
		end := strings.IndexByte(s[1:], s[0])
		if end < 0 {
			return "", "", false
		}
		k, rest = s[1:end+1], s[end+2:]
		if !strings.HasPrefix(rest, ":") {
			return "", "", false
		}
		rest = rest[1:]
	default:
		i := strings.Index(s, ":")
		if i <= 0 || strings.ContainsAny(s[:i], " /$~{}[],") {
			return "", "", false
		}
		k, rest = s[:i], s[i+1:]
	}
	if rest != "" && rest[0] != ' ' {
		return "", "", false
	}
	return k, strings.TrimSpace(rest), true
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// stripYAMLComment drops a # comment that is not inside quotes.
func stripYAMLComment(line string) string {
	var q byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case q != 0:
			if c == q {
				q = 0
			}
		case c == '"' || c == '\'':
			q = c
		case c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return line[:i]
		}
	}
	return line
}

// bracketDepth counts [ and { minus ] and } outside quotes.
func bracketDepth(s string) int {
	d := 0
	var q byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case q != 0:
			if c == q {
				q = 0
			}
		case c == '"' || c == '\'':
			q = c
		case c == '[' || c == '{':
			d++
		case c == ']' || c == '}':
			d--
		}
	}
	return d
}

// splitFlow splits the inside of a flow collection on top-level commas.
func splitFlow(s string) []string {
	var out []string
	d, start := 0, 0
	var q byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case q != 0:
			if c == q {
				q = 0
			}
		case c == '"' || c == '\'':
			q = c
		case c == '[' || c == '{':
			d++
		case c == ']' || c == '}':
			d--
		case c == ',' && d == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
