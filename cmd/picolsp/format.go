package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/format"
)

const formatUsage = `usage: picolsp format [OPTIONS] [PATH]...

Formats PICO-8 text cartridges (.p8) and Lua files (.lua). Use '-' to read
from stdin and write formatted bytes to stdout.

Options:
  --column-width <n>                 maximum display column width (0 = unlimited)
  --line-endings <preserve|unix|windows>
  --indent-type <spaces|tabs>
  --indent-width <n>
  --quote-style <autoPreferDouble|autoPreferSingle|forceDouble|forceSingle>
  --call-parentheses <always|noSingleString|noSingleTable|none|input>
  --space-after-function-names <never|definitions|calls|always>
  --block-newline-gaps <never|preserve>
  --collapse-simple-statement <never|input|functionOnly|conditionalOnly|always>
  --sort-requires
  --range-start <byte>
  --range-end <byte>
  -f, --config-path <file>
  --search-parent-directories
  --no-editorconfig
  -c, --check
  --output-format <standard|unified|json|summary>
  --verify
  --respect-ignores
  --allow-hidden
  --no-ignore-vcs
  --num-threads <n>
  -v, --verbose
  --color <always|auto|never>
  --stdin-filepath <path>
  --glob <pattern>                   repeatable; prefix ! to exclude
`

type formatCLI struct {
	patch          formatOptionPatch
	configPath     string
	searchParents  bool
	noEditorConfig bool
	check          bool
	outputFormat   string
	respectIgnores bool
	allowHidden    bool
	noIgnoreVCS    bool
	numThreads     int
	verbose        bool
	color          string
	stdinFilepath  string
	globs          []string
	rangeStart     *int
	rangeEnd       *int
	paths          []string
}

func formatUsageError(stderr io.Writer, msg string) int {
	fmt.Fprintf(stderr, "picolsp: %s\n%s\n", msg, formatUsage)
	return 2
}

func parseFormatArgs(args []string) (formatCLI, error) {
	cli := formatCLI{
		outputFormat: "standard",
		numThreads:   runtime.NumCPU(),
		color:        "auto",
	}
	if cli.numThreads < 1 {
		cli.numThreads = 1
	}
	endOptions := false
	i := 0
	nextValue := func(hasEq bool, eqVal, name string) (string, error) {
		if hasEq {
			if eqVal == "" {
				return "", fmt.Errorf("option --%s requires a value", name)
			}
			return eqVal, nil
		}
		if i >= len(args) {
			return "", fmt.Errorf("option --%s requires a value", name)
		}
		v := args[i]
		if strings.HasPrefix(v, "-") {
			return "", fmt.Errorf("option --%s requires a value", name)
		}
		i++
		return v, nil
	}
	parseIntOpt := func(v, name string, min, max int) (int, error) {
		n, err := strconv.Atoi(v)
		if err != nil || n < min || (max >= 0 && n > max) {
			if max >= 0 {
				return 0, fmt.Errorf("invalid value %q for --%s (expected integer %d..%d)", v, name, min, max)
			}
			return 0, fmt.Errorf("invalid value %q for --%s (expected integer >= %d)", v, name, min)
		}
		return n, nil
	}
	parseEnumOpt := func(v, name, kind string) (string, error) {
		canonical, ok := canonicalCLIEnum(kind, v)
		if !ok {
			return "", fmt.Errorf("invalid value %q for --%s", v, name)
		}
		return canonical, nil
	}
	for i < len(args) {
		arg := args[i]
		i++
		if endOptions {
			cli.paths = append(cli.paths, arg)
			continue
		}
		if arg == "--" {
			endOptions = true
			continue
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			cli.paths = append(cli.paths, arg)
			continue
		}
		if strings.HasPrefix(arg, "--") {
			name, eqVal, hasEq := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
			noValue := func() error {
				if hasEq {
					return fmt.Errorf("option --%s does not take a value", name)
				}
				return nil
			}
			switch name {
			case "sort-requires":
				if err := noValue(); err != nil {
					return cli, err
				}
				v := true
				cli.patch.SortRequires = &v
			case "check":
				if err := noValue(); err != nil {
					return cli, err
				}
				cli.check = true
			case "verify":
				if err := noValue(); err != nil {
					return cli, err
				}
			case "respect-ignores":
				if err := noValue(); err != nil {
					return cli, err
				}
				cli.respectIgnores = true
			case "allow-hidden":
				if err := noValue(); err != nil {
					return cli, err
				}
				cli.allowHidden = true
			case "no-ignore-vcs":
				if err := noValue(); err != nil {
					return cli, err
				}
				cli.noIgnoreVCS = true
			case "verbose":
				if err := noValue(); err != nil {
					return cli, err
				}
				cli.verbose = true
			case "no-editorconfig":
				if err := noValue(); err != nil {
					return cli, err
				}
				cli.noEditorConfig = true
			case "search-parent-directories":
				if err := noValue(); err != nil {
					return cli, err
				}
				cli.searchParents = true
			case "column-width":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				n, err := parseIntOpt(v, name, 0, 1000)
				if err != nil {
					return cli, err
				}
				if n == 0 {
					n = -1
				}
				cli.patch.ColumnWidth = &n
			case "indent-width":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				n, err := parseIntOpt(v, name, 1, 1000)
				if err != nil {
					return cli, err
				}
				cli.patch.TabSize = &n
			case "indent-type":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				switch strings.ToLower(v) {
				case "spaces":
					b := true
					cli.patch.InsertSpaces = &b
				case "tabs":
					b := false
					cli.patch.InsertSpaces = &b
				default:
					return cli, fmt.Errorf("invalid value %q for --indent-type", v)
				}
			case "line-endings":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				c, err := parseEnumOpt(v, name, "line-endings")
				if err != nil {
					return cli, err
				}
				le := format.LineEndings(c)
				cli.patch.LineEndings = &le
			case "quote-style":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				c, err := parseEnumOpt(v, name, "quote-style")
				if err != nil {
					return cli, err
				}
				qs := format.QuoteStyle(c)
				cli.patch.QuoteStyle = &qs
			case "call-parentheses":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				c, err := parseEnumOpt(v, name, "call-parentheses")
				if err != nil {
					return cli, err
				}
				cp := format.CallParentheses(c)
				cli.patch.CallParentheses = &cp
			case "space-after-function-names":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				c, err := parseEnumOpt(v, name, "space-after-function-names")
				if err != nil {
					return cli, err
				}
				sa := format.SpaceAfterFunctionNames(c)
				cli.patch.SpaceAfterFunctionNames = &sa
			case "block-newline-gaps":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				c, err := parseEnumOpt(v, name, "block-newline-gaps")
				if err != nil {
					return cli, err
				}
				bg := format.BlockNewlineGaps(c)
				cli.patch.BlockNewlineGaps = &bg
			case "collapse-simple-statement":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				c, err := parseEnumOpt(v, name, "collapse-simple-statement")
				if err != nil {
					return cli, err
				}
				cs := format.CollapseSimpleStatement(c)
				cli.patch.CollapseSimpleStatement = &cs
			case "range-start", "range-end":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				n, err := parseIntOpt(v, name, 0, -1)
				if err != nil {
					return cli, err
				}
				if name == "range-start" {
					cli.rangeStart = &n
				} else {
					cli.rangeEnd = &n
				}
			case "config-path":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				cli.configPath = v
			case "output-format":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				v = strings.ToLower(v)
				switch v {
				case "standard", "unified", "json", "summary":
					cli.outputFormat = v
				default:
					return cli, fmt.Errorf("invalid value %q for --output-format", v)
				}
			case "num-threads":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				n, err := parseIntOpt(v, name, 1, -1)
				if err != nil {
					return cli, err
				}
				cli.numThreads = n
			case "color":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				v = strings.ToLower(v)
				switch v {
				case "always", "auto", "never":
					cli.color = v
				default:
					return cli, fmt.Errorf("invalid value %q for --color", v)
				}
			case "stdin-filepath":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				cli.stdinFilepath = v
			case "glob":
				v, err := nextValue(hasEq, eqVal, name)
				if err != nil {
					return cli, err
				}
				cli.globs = append(cli.globs, v)
			default:
				return cli, fmt.Errorf("unknown option %q", arg)
			}
			continue
		}
		// Short options.
		switch arg {
		case "-c":
			cli.check = true
		case "-v":
			cli.verbose = true
		case "-f":
			if i >= len(args) || strings.HasPrefix(args[i], "-") {
				return cli, errors.New("option -f requires a value")
			}
			cli.configPath = args[i]
			i++
		default:
			return cli, fmt.Errorf("unknown option %q", arg)
		}
	}
	if len(cli.paths) == 0 {
		return cli, errors.New("no files provided")
	}
	if cli.outputFormat != "standard" && !cli.check {
		return cli, fmt.Errorf("--output-format %s requires --check", cli.outputFormat)
	}
	if cli.rangeStart != nil && cli.rangeEnd != nil && *cli.rangeStart > *cli.rangeEnd {
		return cli, errors.New("--range-start must not exceed --range-end")
	}
	return cli, nil
}

type formatJob struct {
	Display string
	Abs     string
	Stdin   bool
	PreErr  error
}

type formatJobResult struct {
	Job      formatJob
	Original []byte
	New      []byte
	Changed  bool
	Warnings []string
	Err      error
}

func formatKindForPath(path string) assembly.RootKind {
	if isFormatCartPath(path) {
		return assembly.RootCart
	}
	return assembly.RootStandalone
}

func analyzeFormatCounts(path string, isStdin bool, data []byte, cfg config.Config) (tokens, chars int, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("analysis panic: %v", r)
		}
	}()
	ctx := &cliConfigContext{cfg: cfg}
	kind := formatKindForPath(path)
	if isStdin {
		var unit *analysis.Unit
		if path != "" && path != "-" {
			unit, _ = analyzeCLIStdinWithPath(canonicalCLIPath(path), data, kind, ctx)
		} else {
			unit, _ = analyzeCLIFile("-", data, kind, ctx)
		}
		if unit == nil {
			return 0, 0, errors.New("analysis failed")
		}
		return unit.Tokens.Total, unit.Chars, nil
	}
	abs := canonicalCLIPath(path)
	unit, _ := analyzeCLIFile(abs, data, kind, ctx)
	if unit == nil {
		return 0, 0, errors.New("analysis failed")
	}
	return unit.Tokens.Total, unit.Chars, nil
}

func checkFormatBudget(path string, isStdin bool, before, after []byte, cfg config.Config) error {
	beforeTok, beforeChars, err := analyzeFormatCounts(path, isStdin, before, cfg)
	if err != nil {
		return err
	}
	afterTok, afterChars, err := analyzeFormatCounts(path, isStdin, after, cfg)
	if err != nil {
		return err
	}
	tokenExceeded := beforeTok <= counting.TokenLimit && afterTok > counting.TokenLimit
	charExceeded := beforeChars <= counting.CharLimit && afterChars > counting.CharLimit
	switch {
	case tokenExceeded && charExceeded:
		return format.BudgetLimitsError(afterTok, counting.TokenLimit, afterChars, counting.CharLimit)
	case tokenExceeded:
		return format.TokenBudgetError(afterTok, counting.TokenLimit)
	case charExceeded:
		return format.BudgetError(afterChars, counting.CharLimit)
	}
	return nil
}

func runFormat(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	cli, err := parseFormatArgs(args)
	if err != nil {
		return formatUsageError(stderr, err.Error())
	}
	var explicitLayer *config.Layer
	if cli.configPath != "" {
		layer, path, err := loadExplicitConfig(cli.configPath)
		if err != nil {
			fmt.Fprintf(stderr, "picolsp: %v\n", err)
			return 2
		}
		explicitLayer = layer
		cli.configPath = path
	}
	patterns := cli.globs
	if len(patterns) == 0 {
		patterns = []string{"**/*.p8", "**/*.lua"}
	}
	gs, err := compileGlobSet(patterns)
	if err != nil {
		return formatUsageError(stderr, err.Error())
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	includeVCS := !cli.noIgnoreVCS
	discovery := &formatDiscovery{
		cwd: cwd, globs: gs, allowHidden: cli.allowHidden,
		respectIgnore: cli.respectIgnores, includeVCS: includeVCS,
		ignoreCache: newIgnoreCache(),
	}
	inputs, issues, err := discovery.discover(cli.paths, true)
	if err != nil {
		fmt.Fprintf(stderr, "picolsp: %v\n", err)
		return 2
	}
	var jobs []formatJob
	for _, in := range inputs {
		jobs = append(jobs, formatJob{Display: in.Display, Abs: in.Abs, Stdin: in.Stdin})
	}
	for _, issue := range issues {
		jobs = append(jobs, formatJob{Display: issue.Path, PreErr: issue.Err})
	}
	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].Display < jobs[j].Display })

	var stdinData []byte
	var stdinErr error
	for _, job := range jobs {
		if job.Stdin {
			stdinData, stdinErr = io.ReadAll(stdin)
			break
		}
	}

	resolver := &formatConfigResolver{
		explicitLayer: explicitLayer, explicitPath: cli.configPath,
		searchParents: cli.searchParents, noEditorConfig: cli.noEditorConfig,
	}
	results := make([]formatJobResult, len(jobs))
	workers := cli.numThreads
	if workers < 1 {
		workers = 1
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}
	if len(jobs) == 0 {
		return 0
	}
	indexCh := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range indexCh {
				job := jobs[idx]
				res := formatJobResult{Job: job}
				if job.PreErr != nil {
					res.Err = job.PreErr
					results[idx] = res
					continue
				}
				var data []byte
				if job.Stdin {
					if stdinErr != nil {
						res.Err = stdinErr
						results[idx] = res
						continue
					}
					data = append([]byte(nil), stdinData...)
				} else {
					data, res.Err = os.ReadFile(job.Abs)
					if res.Err != nil {
						results[idx] = res
						continue
					}
				}
				res.Original = data
				configPathForFile := job.Abs
				startDir := filepath.Dir(job.Abs)
				displayKindPath := job.Display
				if job.Stdin {
					if cli.stdinFilepath != "" {
						abs, err := filepath.Abs(cli.stdinFilepath)
						if err != nil {
							res.Err = err
							results[idx] = res
							continue
						}
						configPathForFile = abs
						startDir = filepath.Dir(abs)
						displayKindPath = cli.stdinFilepath
						if isBinCartPath(cli.stdinFilepath) {
							res.Err = errors.New("unsupported binary cartridge format")
							results[idx] = res
							continue
						}
					} else {
						configPathForFile = ""
						startDir = cwd
						displayKindPath = "-"
					}
				}
				if cwd == "" && startDir == "" {
					startDir = "."
				}
				if job.Stdin && cli.stdinFilepath != "" && cli.respectIgnores {
					abs := configPathForFile
					base := discovery.baseRootFor(abs)
					m := discovery.matcherFor(base)
					rel := relativeForGlob(cwd, base, abs)
					if !gs.match(rel) || m.ignored(abs, false) {
						res.Original = data
						res.New = data
						results[idx] = res
						continue
					}
				}
				opts, cfg, warnings, err := resolver.resolveCLI(configPathForFile, startDir, cli.patch)
				if err != nil {
					res.Err = err
					results[idx] = res
					continue
				}
				res.Warnings = warnings
				isCart := isFormatCartPath(displayKindPath)
				var fres *format.Result
				if cli.rangeStart != nil || cli.rangeEnd != nil {
					startByte := 0
					endByte := len(data)
					if cli.rangeStart != nil {
						startByte = *cli.rangeStart
						if startByte > len(data) {
							startByte = len(data)
						}
					}
					if cli.rangeEnd != nil {
						if *cli.rangeEnd >= len(data)-1 {
							endByte = len(data)
						} else {
							endByte = *cli.rangeEnd + 1
						}
					}
					if startByte > endByte {
						res.Err = fmt.Errorf("range start %d exceeds end %d", startByte, endByte)
						results[idx] = res
						continue
					}
					fres, err = format.FormatRange(data, isCart, opts, startByte, endByte)
				} else {
					fres, err = format.FormatDocument(data, isCart, opts)
				}
				if err != nil {
					res.Err = err
					results[idx] = res
					continue
				}
				if !bytes.Equal(fres.NewText, data) {
					if err := checkFormatBudget(displayKindPath, job.Stdin, data, fres.NewText, cfg); err != nil {
						res.Err = err
						results[idx] = res
						continue
					}
				}
				res.New = fres.NewText
				res.Changed = !bytes.Equal(fres.NewText, data)
				results[idx] = res
			}
		}()
	}
	for i := range jobs {
		indexCh <- i
	}
	close(indexCh)
	wg.Wait()

	color := ansiColorEnabled(cli.color, stdout)
	warned := map[string]bool{}
	hadError := false
	hadDiff := false
	for _, res := range results {
		for _, w := range res.Warnings {
			if warned[w] {
				continue
			}
			warned[w] = true
			fmt.Fprintf(stderr, "picolsp: %s\n", w)
		}
		if res.Err != nil {
			hadError = true
			fmt.Fprintf(stderr, "picolsp: %s: %v\n", res.Job.Display, res.Err)
			continue
		}
		if cli.verbose {
			fmt.Fprintf(stderr, "picolsp: formatted %s\n", res.Job.Display)
		}
		if res.Changed && cli.check {
			hadDiff = true
			switch cli.outputFormat {
			case "standard":
				writeStandardDiff(stdout, res.Job.Display, res.Original, res.New, color)
			case "unified":
				writeUnifiedDiff(stdout, res.Original, res.New)
			case "json":
				if err := writeJSONDiff(stdout, res.Job.Display, res.Original, res.New); err != nil {
					fmt.Fprintf(stderr, "picolsp: %v\n", err)
					hadError = true
				}
			case "summary":
				fmt.Fprintln(stdout, res.Job.Display)
			}
			continue
		}
		if cli.check {
			continue
		}
		if res.Job.Stdin {
			if _, err := stdout.Write(res.New); err != nil {
				fmt.Fprintf(stderr, "picolsp: %v\n", err)
				hadError = true
			}
			continue
		}
		if !res.Changed {
			continue
		}
		fi, err := os.Stat(res.Job.Abs)
		if err != nil {
			hadError = true
			fmt.Fprintf(stderr, "picolsp: %s: %v\n", res.Job.Display, err)
			continue
		}
		if err := os.WriteFile(res.Job.Abs, res.New, fi.Mode().Perm()); err != nil {
			hadError = true
			fmt.Fprintf(stderr, "picolsp: %s: %v\n", res.Job.Display, err)
		}
	}
	if hadError {
		return 2
	}
	if cli.check && hadDiff {
		return 1
	}
	return 0
}
