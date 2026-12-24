package main

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/asimmons91/picolsp/internal/config"
)

type globRule struct {
	pattern string
	negated bool
}

type globSet struct {
	rules       []globRule
	hasPositive bool
}

func compileGlobSet(patterns []string) (globSet, error) {
	var gs globSet
	for _, raw := range patterns {
		pat := raw
		neg := false
		if strings.HasPrefix(pat, "!") {
			neg = true
			pat = pat[1:]
		}
		if pat == "" {
			return gs, fmt.Errorf("empty glob pattern")
		}
		if err := config.ParseGlob(pat); err != nil {
			return gs, fmt.Errorf("invalid glob pattern %q: %w", raw, err)
		}
		gs.rules = append(gs.rules, globRule{pattern: pat, negated: neg})
		if !neg {
			gs.hasPositive = true
		}
	}
	return gs, nil
}

func (g globSet) match(rel string) bool {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "./")
	matched := !g.hasPositive
	for _, r := range g.rules {
		ok, err := config.Match(r.pattern, rel)
		if err != nil || !ok {
			continue
		}
		matched = !r.negated
	}
	return matched
}

type formatInput struct {
	Display string
	Abs     string
	Stdin   bool
}

func findVCSRoot(abs string) string {
	dir := abs
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		dir = filepath.Dir(abs)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func isAncestorOrSame(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

type ignoreRule struct {
	base     string
	negated  bool
	dirOnly  bool
	re       *regexp.Regexp
	original string
}

type ignoreCache struct {
	mu    sync.Mutex
	files map[string][]ignoreRule
}

func newIgnoreCache() *ignoreCache {
	return &ignoreCache{files: map[string][]ignoreRule{}}
}

func gitignorePatternToRegex(pattern string) (*regexp.Regexp, bool, error) {
	pat := pattern
	dirOnly := false
	if strings.HasSuffix(pat, "/") {
		dirOnly = true
		pat = strings.TrimSuffix(pat, "/")
	}
	anchored := false
	if strings.HasPrefix(pat, "/") {
		anchored = true
		pat = strings.TrimPrefix(pat, "/")
	} else if strings.Contains(pat, "/") {
		anchored = true
	}
	var b strings.Builder
	if anchored {
		b.WriteString("^")
	} else {
		b.WriteString("(?:^|.*/)")
	}
	for i := 0; i < len(pat); {
		c := pat[i]
		switch c {
		case '*':
			if i+1 < len(pat) && pat[i+1] == '*' {
				for i < len(pat) && pat[i] == '*' {
					i++
				}
				if i < len(pat) && pat[i] == '/' {
					b.WriteString("(?:.*/)?")
					i++
				} else {
					b.WriteString(".*")
				}
				continue
			}
			b.WriteString("[^/]*")
			i++
		case '?':
			b.WriteString("[^/]")
			i++
		case '[':
			i++
			if i >= len(pat) {
				return nil, false, fmt.Errorf("unterminated character class")
			}
			var cb strings.Builder
			cb.WriteByte('[')
			if pat[i] == '!' || pat[i] == '^' {
				cb.WriteByte('^')
				i++
			}
			closed := false
			for i < len(pat) {
				ch := pat[i]
				i++
				if ch == ']' {
					closed = true
					break
				}
				if ch == '\\' && i < len(pat) {
					cb.WriteByte('\\')
					cb.WriteByte(pat[i])
					i++
					continue
				}
				if ch == '[' || ch == '\\' {
					cb.WriteByte('\\')
				}
				cb.WriteByte(ch)
			}
			if !closed {
				return nil, false, fmt.Errorf("unterminated character class")
			}
			cb.WriteByte(']')
			b.WriteString(cb.String())
		case '\\':
			if i+1 >= len(pat) {
				b.WriteString(regexp.QuoteMeta("\\"))
				i++
				continue
			}
			r := pat[i+1]
			b.WriteString(regexp.QuoteMeta(string(r)))
			i += 2
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
			i++
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	return re, dirOnly, err
}

func parseIgnoreFile(path, base string) ([]ignoreRule, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rules []ignoreRule
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		neg := false
		if strings.HasPrefix(line, "!") {
			neg = true
			line = line[1:]
		} else if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
			line = line[1:]
		}
		if line == "" {
			continue
		}
		re, dirOnly, err := gitignorePatternToRegex(line)
		if err != nil {
			continue
		}
		rules = append(rules, ignoreRule{
			base: base, negated: neg, dirOnly: dirOnly, re: re, original: line,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return rules, nil
}

func (c *ignoreCache) rulesFor(path, base string) []ignoreRule {
	c.mu.Lock()
	defer c.mu.Unlock()
	if rules, ok := c.files[path]; ok {
		return rules
	}
	rules, err := parseIgnoreFile(path, base)
	if err != nil {
		rules = nil
	}
	c.files[path] = rules
	return rules
}

type ignoreMatcher struct {
	cache        *ignoreCache
	root         string
	includeVCS   bool
	includePicol bool
}

func (m *ignoreMatcher) rulesForFile(abs string) []ignoreRule {
	abs = filepath.Clean(abs)
	dir := filepath.Dir(abs)
	if fi, err := os.Stat(abs); err == nil && fi.IsDir() {
		dir = abs
	}
	root := m.root
	if root == "" || !isAncestorOrSame(root, abs) {
		root = dir
	}
	var dirs []string
	for d := dir; ; d = filepath.Dir(d) {
		if isAncestorOrSame(root, d) {
			dirs = append(dirs, d)
		}
		parent := filepath.Dir(d)
		if parent == d || d == root {
			break
		}
	}
	// Reverse to parent -> child order.
	for i, j := 0, len(dirs)-1; i < j; i, j = i+1, j-1 {
		dirs[i], dirs[j] = dirs[j], dirs[i]
	}
	var rules []ignoreRule
	if m.includeVCS {
		for _, d := range dirs {
			p := filepath.Join(d, ".gitignore")
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				rules = append(rules, m.cache.rulesFor(p, d)...)
			}
		}
		if infoRoot := findVCSRoot(abs); infoRoot != "" {
			p := filepath.Join(infoRoot, ".git", "info", "exclude")
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				// info/exclude is lower precedence than .gitignore; prepend
				// its rules so directory .gitignore rules can override.
				rules = append(m.cache.rulesFor(p, infoRoot), rules...)
			}
		}
	}
	if m.includePicol {
		for _, d := range dirs {
			p := filepath.Join(d, ".picolspignore")
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				rules = append(rules, m.cache.rulesFor(p, d)...)
			}
		}
	}
	return rules
}

func (m *ignoreMatcher) ignored(abs string, isDir bool) bool {
	abs = filepath.Clean(abs)
	rules := m.rulesForFile(abs)
	if len(rules) == 0 {
		return false
	}
	// Test the target and each ancestor directory under any rule base; an
	// ignored parent directory ignores its descendants unless the directory
	// itself is negated.
	root := m.root
	if root == "" || !isAncestorOrSame(root, abs) {
		root = filepath.Dir(abs)
	}
	var candidates []string
	for d := abs; ; d = filepath.Dir(d) {
		if isAncestorOrSame(root, d) && d != root {
			candidates = append(candidates, d)
		}
		parent := filepath.Dir(d)
		if parent == d || d == root {
			break
		}
	}
	for i, j := 0, len(candidates)-1; i < j; i, j = i+1, j-1 {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	}
	for _, candidate := range candidates {
		candIsDir := candidate != abs || isDir
		matched := false
		for _, r := range rules {
			if !isAncestorOrSame(r.base, candidate) {
				continue
			}
			if candIsDir && r.base == candidate {
				// Ignore rules inside a directory apply to its entries, not to
				// the directory itself (e.g. '*' + '!keep.lua' in sub/).
				continue
			}
			if r.dirOnly && !candIsDir {
				continue
			}
			rel, err := filepath.Rel(r.base, candidate)
			if err != nil {
				continue
			}
			rel = filepath.ToSlash(rel)
			if r.re.MatchString(rel) {
				matched = !r.negated
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func relativeForGlob(cwd, walkRoot, abs string) string {
	if cwd != "" {
		if rel, err := filepath.Rel(cwd, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	if walkRoot != "" {
		if rel, err := filepath.Rel(walkRoot, abs); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(abs)
}

func isFormatLuaPath(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".lua")
}

func isFormatCartPath(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".p8") && !strings.HasSuffix(lower, ".p8.png") && !strings.HasSuffix(lower, ".p8.rom")
}

func isSupportedFormatPath(path string) bool {
	return isFormatLuaPath(path) || isFormatCartPath(path)
}

type formatDiscovery struct {
	cwd           string
	globs         globSet
	allowHidden   bool
	respectIgnore bool
	includeVCS    bool
	ignoreCache   *ignoreCache
}

func (d *formatDiscovery) matcherFor(root string) *ignoreMatcher {
	return &ignoreMatcher{
		cache: d.ignoreCache, root: root, includeVCS: d.includeVCS, includePicol: true,
	}
}

func (d *formatDiscovery) discover(args []string, explicit bool) ([]formatInput, []formatInputIssue, error) {
	var inputs []formatInput
	var issues []formatInputIssue
	seen := map[string]bool{}
	var seenInfos []os.FileInfo
	add := func(display, abs string, stdin bool) {
		if stdin {
			if seen["-"] {
				return
			}
			seen["-"] = true
			inputs = append(inputs, formatInput{Display: display, Abs: abs, Stdin: true})
			return
		}
		// Existing paths dedupe by filesystem identity so case-insensitive
		// aliases on macOS/Windows and symlink aliases resolve to one job.
		var info os.FileInfo
		if fi, err := os.Stat(abs); err == nil {
			info = fi
			for _, prev := range seenInfos {
				if os.SameFile(prev, fi) {
					return
				}
			}
		}
		key := abs
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			key = resolved
		} else if resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
			// Dangling final symlinks can still alias through their parent.
			key = filepath.Join(resolvedParent, filepath.Base(abs))
		}
		if seen[key] {
			return
		}
		seen[key] = true
		if info != nil {
			seenInfos = append(seenInfos, info)
		}
		inputs = append(inputs, formatInput{Display: display, Abs: abs})
	}
	for _, arg := range args {
		if arg == "-" {
			if seen["-"] {
				issues = append(issues, formatInputIssue{Path: "-", Err: fmt.Errorf("stdin can only be read once")})
				continue
			}
			add("-", "", true)
			continue
		}
		abs, err := filepath.Abs(arg)
		if err != nil {
			issues = append(issues, formatInputIssue{Path: arg, Err: err})
			continue
		}
		fi, err := os.Stat(abs)
		if err != nil {
			issues = append(issues, formatInputIssue{Path: arg, Err: err})
			continue
		}
		if !fi.IsDir() {
			if isBinCartPath(arg) {
				issues = append(issues, formatInputIssue{Path: arg, Err: fmt.Errorf("unsupported binary cartridge format")})
				continue
			}
			if !isSupportedFormatPath(arg) {
				issues = append(issues, formatInputIssue{Path: arg, Err: fmt.Errorf("unsupported file type (expected .p8 or .lua)")})
				continue
			}
			base := d.baseRootFor(abs)
			m := d.matcherFor(base)
			if d.respectIgnore {
				rel := relativeForGlob(d.cwd, base, abs)
				if !d.globs.match(rel) {
					continue
				}
				if m.ignored(abs, false) {
					continue
				}
			}
			add(arg, abs, false)
			continue
		}
		walkRoot := abs
		if lst, err := os.Lstat(abs); err == nil && lst.Mode()&os.ModeSymlink != 0 {
			if resolved, err := filepath.EvalSymlinks(abs); err == nil {
				walkRoot = resolved
			}
		}
		base := d.baseRootFor(abs)
		m := d.matcherFor(base)
		err = filepath.WalkDir(walkRoot, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if path == walkRoot {
				return nil
			}
			relToRoot, err := filepath.Rel(walkRoot, path)
			if err != nil {
				return nil
			}
			logicalPath := filepath.Join(abs, relToRoot)
			name := entry.Name()
			if entry.IsDir() {
				if name == ".git" || (!d.allowHidden && strings.HasPrefix(name, ".")) {
					return filepath.SkipDir
				}
				if m.ignored(logicalPath, true) {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.allowHidden && strings.HasPrefix(name, ".") {
				return nil
			}
			if !isSupportedFormatPath(logicalPath) || isBinCartPath(logicalPath) {
				return nil
			}
			if m.ignored(logicalPath, false) {
				return nil
			}
			rel := relativeForGlob(d.cwd, abs, logicalPath)
			if !d.globs.match(rel) {
				return nil
			}
			display := filepath.Join(arg, relToRoot)
			if arg == "." {
				display = relToRoot
			}
			add(display, logicalPath, false)
			return nil
		})
		if err != nil {
			issues = append(issues, formatInputIssue{Path: arg, Err: err})
		}
	}
	sort.SliceStable(inputs, func(i, j int) bool { return inputs[i].Display < inputs[j].Display })
	sort.SliceStable(issues, func(i, j int) bool { return issues[i].Path < issues[j].Path })
	return inputs, issues, nil
}

func (d *formatDiscovery) baseRootFor(abs string) string {
	if vcs := findVCSRoot(abs); vcs != "" {
		return vcs
	}
	if d.cwd != "" && isAncestorOrSame(d.cwd, abs) {
		return d.cwd
	}
	if fi, err := os.Stat(abs); err == nil && fi.IsDir() {
		return abs
	}
	return filepath.Dir(abs)
}

type formatInputIssue struct {
	Path string
	Err  error
}
