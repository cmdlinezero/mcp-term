package internal

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// WalkthroughItem is either authored narration or a reference to a recorded command.
type WalkthroughItem struct {
	Text        string
	Record      *CommandLog
	TypingDelay time.Duration
	TypingSet   bool // True when Markdown explicitly sets typing, including 0s.
	SourceFile  string
	Kind        string // step, task, narration, paragraph, info, warn, hint
}

var (
	boundID         = regexp.MustCompile(`(?:^|\s)command-id="([^"]+)"`)
	typingAttribute = regexp.MustCompile(`(?:^|\s)typing="?([0-9]+(?:ms|s))"?`)
	boundFile       = regexp.MustCompile(`(?:^|\s)file-id="([^"]+)"`)
	markdownLink    = regexp.MustCompile(`\[([^]]+)\]\([^)]+\)`)
	listPrefix      = regexp.MustCompile(`^\s*(?:[-*+]\s+|[0-9]+\.\s+)`)
)

// renderInline protects code spans before simplifying prose markup.
// This is intentionally a lightweight inline renderer, not CommonMark.
func renderInline(s string) string {
	var out strings.Builder
	start := 0
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		end := i + 1
		for end < len(s) && s[end] == '`' {
			end++
		}
		close := end
		for close < len(s) {
			if s[close] != '`' {
				close++
				continue
			}
			j := close + 1
			for j < len(s) && s[j] == '`' {
				j++
			}
			if j-close == end-i {
				break
			}
			close = j
		}
		if close == len(s) {
			i = end
			continue
		}
		out.WriteString(renderProse(s[start:i]))
		out.WriteString(s[end:close])
		i = close + end - i
		start = i
	}
	out.WriteString(renderProse(s[start:]))
	return out.String()
}

// Strip paired emphasis delimiters only at word boundaries. Preserve literal
// underscores and asterisks within identifiers and unmatched punctuation.
func renderProse(s string) string {
	s = markdownLink.ReplaceAllString(s, "$1")
	r := []rune(s)
	word := func(c rune) bool { return unicode.IsLetter(c) || unicode.IsNumber(c) }
	var out strings.Builder
	for i := 0; i < len(r); {
		c := r[i]
		if c != '*' && c != '_' {
			out.WriteRune(c)
			i++
			continue
		}
		end := i + 1
		for end < len(r) && r[end] == c {
			end++
		}
		if (i == 0 || !word(r[i-1])) && end < len(r) && !unicode.IsSpace(r[end]) && end-i <= 3 {
			for j := end; j < len(r); {
				if r[j] != c {
					j++
					continue
				}
				k := j + 1
				for k < len(r) && r[k] == c {
					k++
				}
				if k-j == end-i && j > end && !unicode.IsSpace(r[j-1]) && (k == len(r) || !word(r[k])) {
					out.WriteString(renderProse(string(r[end:j])))
					end = k
					goto next
				}
				j = k
			}
		}
		out.WriteString(string(r[i:end]))
	next:
		i = end
	}
	return out.String()
}

// ParseWalkthrough reads the presentation order from Markdown. Nonterminal code,
// Hugo shortcodes and front matter are not displayed in the terminal cast.
func ParseWalkthrough(data []byte, entries []CommandLog, logPath string) ([]WalkthroughItem, error) {
	if err := ValidateCastRecords(entries); err != nil {
		return nil, err
	}
	byID := make(map[string]CommandLog, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}
	lines := strings.Split(string(data), "\n")
	items := make([]WalkthroughItem, 0)
	used := make(map[string]bool)
	front := len(lines) > 0 && strings.TrimSpace(lines[0]) == "---"
	inFence := false
	var fenceMarker string
	var opening string
	var script []string
	startLine := 0
	var paragraph []string
	flushParagraph := func() {
		if len(paragraph) == 0 {
			return
		}
		text := renderInline(strings.Join(paragraph, ""))
		if text != "" {
			items = append(items, WalkthroughItem{Text: text, Kind: "paragraph"})
		}
		paragraph = nil
	}
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if front {
			if i > 0 && trim == "---" {
				front = false
			}
			continue
		}
		if !inFence && strings.HasPrefix(trim, "```") {
			flushParagraph()
			inFence = true
			fenceMarker = "```"
			opening = trim
			script = nil
			startLine = i + 1
			continue
		}
		if inFence {
			if strings.HasPrefix(trim, fenceMarker) && strings.Trim(trim, "` ") == "" {
				inFence = false
				m := fenceStart.FindStringSubmatch(opening + "\n")
				if m == nil {
					continue
				}
				if !activeFence(fenceAttrs(m)) {
					if kind := strings.ToLower(m[2]); kind == "info" || kind == "warn" || kind == "hint" {
						body := strings.TrimSpace(strings.Join(script, "\n"))
						if body != "" {
							items = append(items, WalkthroughItem{Text: body, Kind: kind})
						}
					}
					continue
				}
				id := boundID.FindStringSubmatch(fenceAttrs(m))
				file := boundFile.FindStringSubmatch(fenceAttrs(m))
				if id == nil || file == nil {
					return nil, fmt.Errorf("line %d: terminal fence requires command-id and file-id", startLine)
				}
				if file[1] != filepath.Base(logPath) {
					return nil, fmt.Errorf("line %d: file-id %q does not match log %q", startLine, file[1], filepath.Base(logPath))
				}
				if used[id[1]] {
					return nil, fmt.Errorf("line %d: repeated command-id %q", startLine, id[1])
				}
				e, ok := byID[id[1]]
				if !ok {
					return nil, fmt.Errorf("line %d: command-id %q not found in recording", startLine, id[1])
				}
				expected := strings.Join(script, "\n")
				sourceFile := ""
				if dest := destAttr.FindStringSubmatch(fenceAttrs(m)); dest != nil {
					sourceFile = dest[1]
					expected = sourceScript(LabCommand{Script: normalizeLabScript(expected), File: sourceFile})
				} else if m[2] != "bash" && m[2] != "sh" {
					return nil, fmt.Errorf("line %d: source block requires file=", startLine)
				}
				if err := parseInterrupt(fenceAttrs(m), &LabCommand{File: sourceFile}); err != nil {
					return nil, fmt.Errorf("line %d: %w", startLine, err)
				}
				if normalizeLabScript(expected) != normalizeLabScript(recordedScript(e)) {
					return nil, fmt.Errorf("line %d: command text differs from recorded execution %q", startLine, id[1])
				}
				used[id[1]] = true
				copyRecord := e
				var delay time.Duration
				typingSet := false
				if attr := typingAttribute.FindStringSubmatch(fenceAttrs(m)); attr != nil {
					var err error
					typingSet = true
					delay, err = time.ParseDuration(attr[1])
					if err != nil || delay < 0 {
						return nil, fmt.Errorf("line %d: invalid typing duration %q", startLine, attr[1])
					}
				}
				items = append(items, WalkthroughItem{Record: &copyRecord, TypingDelay: delay, TypingSet: typingSet, SourceFile: sourceFile})
				continue
			}
			script = append(script, line)
			continue
		}
		if match := stepStart.FindStringSubmatch(line); match != nil {
			flushParagraph()
			items = append(items, WalkthroughItem{Text: "\n=== " + match[1] + " ===\n", Kind: "step"})
			continue
		}
		if trim == "" || strings.HasPrefix(trim, "{{<") || strings.HasPrefix(trim, "<!--") || strings.HasPrefix(trim, "-->") {
			flushParagraph()
			continue
		}
		// Keep structural lines separate; only ordinary prose is reflowed.
		structural := strings.HasPrefix(trim, "#") || listPrefix.MatchString(trim) ||
			strings.Contains(trim, "|") ||
			strings.HasPrefix(trim, ">") || strings.HasPrefix(trim, "~~~") ||
			strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") ||
			trim == "---" || trim == "***" || trim == "___"
		if !structural {
			if len(paragraph) > 0 && !strings.HasSuffix(paragraph[len(paragraph)-1], "\n") {
				paragraph = append(paragraph, " ")
			}
			raw := strings.TrimSuffix(line, "\r")
			if strings.HasSuffix(raw, "  ") {
				trim += "\n"
			} else if strings.HasSuffix(raw, "\\") {
				trim = strings.TrimSuffix(trim, "\\") + "\n"
			}
			paragraph = append(paragraph, trim)
			continue
		}
		flushParagraph()
		kind := "narration"
		if strings.HasPrefix(trim, "### ") {
			kind = "task"
		}
		if strings.HasPrefix(trim, "#") {
			trim = strings.TrimSpace(strings.TrimLeft(trim, "#"))
		}
		if kind != "task" {
			trim = listPrefix.ReplaceAllString(trim, "")
		}
		trim = renderInline(trim)
		if trim != "" {
			items = append(items, WalkthroughItem{Text: trim, Kind: kind})
		}
	}
	flushParagraph()
	if inFence {
		return nil, fmt.Errorf("line %d: unclosed code fence", startLine)
	}
	if len(used) == 0 {
		return nil, fmt.Errorf("no bound terminal commands found")
	}
	return items, nil
}

// WriteWalkthroughCast writes a guided cast with authored narration and recorded
// outputs. It does not execute commands or infer stdout/stderr chunk timing.
func WriteWalkthroughCast(w io.Writer, items []WalkthroughItem, showExitCode ...bool) error {
	return WriteWalkthroughCastThemed(w, items, "", showExitCode...)
}

// WalkthroughPresentation controls only generated cast events, never recordings.
type WalkthroughPresentation struct {
	OperationDelay  time.Duration
	TypingSpeed     time.Duration  // Default typing delay; zero uses 25ms.
	TypingOverride  *time.Duration // CLI override; explicit zero disables animation.
	SourceLineDelay time.Duration  // Optional line-by-line source reveal; zero displays immediately.
	SourceReveal    string         // "" or "lines" (legacy), "smooth" (GIF-friendly chunks).
	Title           string         // Optional terminal header title.
	Mode            string         // tutorial (default) or demo.
}

func WriteWalkthroughCastThemed(w io.Writer, items []WalkthroughItem, theme string, showExitCode ...bool) error {
	return WriteWalkthroughCastPolished(w, items, theme, WalkthroughPresentation{OperationDelay: 700 * time.Millisecond}, showExitCode...)
}

// WriteWalkthroughCastPolished renders bound Markdown with explicit inter-operation pacing.
func WriteWalkthroughCastPolished(w io.Writer, items []WalkthroughItem, theme string, presentation WalkthroughPresentation, showExitCode ...bool) error {
	if presentation.TypingSpeed < 0 || presentation.TypingSpeed > 30*time.Second {
		return fmt.Errorf("typing speed must be between 0 and 30s")
	}
	if presentation.TypingOverride != nil && (*presentation.TypingOverride < 0 || *presentation.TypingOverride > 30*time.Second) {
		return fmt.Errorf("typing override must be between 0 and 30s")
	}
	if presentation.OperationDelay < 0 || presentation.OperationDelay > 30*time.Second {
		return fmt.Errorf("operation delay must be between 0 and 30s")
	}
	if presentation.SourceLineDelay < 0 || presentation.SourceLineDelay > 30*time.Second {
		return fmt.Errorf("source line delay must be between 0 and 30s")
	}
	if presentation.SourceReveal != "" && presentation.SourceReveal != "lines" && presentation.SourceReveal != "smooth" {
		return fmt.Errorf("invalid source reveal %q (use lines or smooth)", presentation.SourceReveal)
	}
	if err := ValidateHighlightTheme(theme); err != nil {
		return err
	}
	var err error
	items, err = selectWalkthroughItems(items, presentation.Mode)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(w)
	header := map[string]any{"version": 2, "width": 100, "height": 30, "timestamp": int64(0), "env": map[string]string{"TERM": "xterm-256color"}}
	for _, item := range items {
		if item.Record != nil {
			ts, err := time.Parse(time.RFC3339Nano, item.Record.Timestamp)
			if err != nil {
				return err
			}
			header["timestamp"] = ts.Unix()
			break
		}
	}
	if err := writeCastJSON(bw, header); err != nil {
		return err
	}
	elapsed := 0.0
	emit := func(s string) error {
		return writeCastJSON(bw, []any{elapsed, "o", normalizeTerminal(s)})
	}
	// The header uses printable ANSI styling only, without cursor positioning.
	title := strings.TrimSpace(presentation.Title)
	if title == "" {
		title = "TermCast walkthrough"
	}
	if strings.ContainsAny(title, "\r\n\x1b") {
		return fmt.Errorf("walkthrough title must be a single plain-text line")
	}
	if err := emit("\x1b[2m┌─ " + title + " ─┐\x1b[0m\r\n"); err != nil {
		return err
	}
	// Directory context is inferred only from successful, simple standalone cd commands.
	// No initial directory is invented: the prompt remains "$ " until known.
	cwd := ""
	advance := func() { elapsed += presentation.OperationDelay.Seconds() }
	for _, item := range items {
		if item.Record == nil {
			text := item.Text
			switch item.Kind {
			case "paragraph":
				text = wrapCallout(strings.TrimSuffix(text, "\n"), 100)
			case "info", "warn", "hint":
				prefix, color := "INFO", "\x1b[32m"
				if item.Kind == "warn" {
					prefix, color = "WARN", "\x1b[31m"
				}
				if item.Kind == "hint" {
					prefix, color = "HINT", "\x1b[36m"
				}
				if theme == "" {
					color = ""
				}
				reset := ""
				if color != "" {
					reset = "\x1b[0m"
				}
				// Printable delimiters remain visible in uncolored exports and GIFs.
				header := "── " + prefix + " ──"
				// Fixed, compact framing: half of the 100-column cast width,
				// capped at 40 columns. Never grow with callout content.
				const ruleWidth = 40
				text = color + header + reset + "\r\n" + wrapCallout(text, 100) + "\r\n" + color + strings.Repeat("─", ruleWidth) + reset
			}
			if err := emit("\r\n" + text + "\r\n"); err != nil {
				return err
			}
			advance()
			continue
		}
		e := item.Record
		typingDelay := 50 * time.Millisecond
		if presentation.TypingSpeed != 0 {
			typingDelay = presentation.TypingSpeed
		}
		if item.TypingSet || item.TypingDelay != 0 {
			typingDelay = item.TypingDelay
		}
		if presentation.TypingOverride != nil {
			typingDelay = *presentation.TypingOverride
		}
		script := recordedScript(*e)
		if item.SourceFile != "" {
			// Source-file operations have a visible destination, not a misleading shell prompt.
			if err := emit("\r\n\r\n\x1b[2m── " + item.SourceFile + " ──\x1b[0m\r\n"); err != nil {
				return err
			}
			script = strings.TrimPrefix(script, "write-file "+item.SourceFile+"\n")
		}
		highlighted := HighlightCastInput(script, theme)
		// Keep the existing Go syntax mode for file bodies, without displaying the
		// internal write-file recording representation.
		if item.SourceFile != "" && theme != "" {
			colored := HighlightCastInput(recordedScript(*e), theme)
			if pos := strings.IndexByte(colored, '\n'); pos >= 0 {
				highlighted = colored[pos+1:]
			}
		}
		prompt := "$ "
		if cwd != "" {
			prompt = cwd + " $ "
		}
		if item.SourceFile != "" {
			prompt = ""
		}
		continuation := strings.Repeat(" ", max(0, utf8.RuneCountInString(prompt)-2)) + "> "
		if item.SourceFile != "" && presentation.SourceReveal == "smooth" {
			if err := emit("\r\n"); err != nil {
				return err
			}
			// Short bursts yield more GIF frames than whole-line events.
			// Keep ANSI SGR escapes intact and never split UTF-8 runes.
			for _, chunk := range smoothSourceChunks(highlighted, 8) {
				if err := emit(chunk); err != nil {
					return err
				}
				elapsed += 0.025
			}
			if !strings.HasSuffix(highlighted, "\n") {
				if err := emit("\r\n"); err != nil {
					return err
				}
			}
		} else if item.SourceFile != "" && presentation.SourceLineDelay > 0 {
			if err := emit("\r\n"); err != nil {
				return err
			}
			// Split only on actual newlines; ANSI color sequences remain intact.
			for _, line := range strings.SplitAfter(highlighted, "\n") {
				if line == "" {
					continue
				}
				if err := emit(line); err != nil {
					return err
				}
				elapsed += presentation.SourceLineDelay.Seconds()
			}
			if !strings.HasSuffix(highlighted, "\n") {
				if err := emit("\r\n"); err != nil {
					return err
				}
			}
		} else if typingDelay <= 0 {
			if err := emit("\r\n\r\n" + prompt + continuationLines(highlighted, continuation) + "\r\n"); err != nil {
				return err
			}
		} else {
			if err := emit("\r\n\r\n" + prompt); err != nil {
				return err
			}
			// ANSI SGR sequences are instantaneous; visible runes consume typing time.
			// Newlines are normalized as terminal line breaks, not literal LF.
			for len(highlighted) > 0 {
				if highlighted[0] == '\x1b' {
					end := strings.IndexByte(highlighted, 'm')
					if end < 0 {
						return fmt.Errorf("unterminated highlight escape")
					}
					if err := writeCastJSON(bw, []any{elapsed, "o", highlighted[:end+1]}); err != nil {
						return err
					}
					highlighted = highlighted[end+1:]
					continue
				}
				r, width := utf8.DecodeRuneInString(highlighted)
				chunk := highlighted[:width]
				if r == '\n' {
					chunk = "\r\n"
					if len(highlighted) > width {
						chunk += continuation
					}
				}
				if err := writeCastJSON(bw, []any{elapsed, "o", chunk}); err != nil {
					return err
				}
				elapsed += typingDelay.Seconds()
				highlighted = highlighted[width:]
			}
			if err := emit("\r\n"); err != nil {
				return err
			}
		}
		if e.Stdout != "" {
			if err := emit(e.Stdout); err != nil {
				return err
			}
		}
		if e.Stderr != "" {
			if err := emit(e.Stderr); err != nil {
				return err
			}
		}
		if e.CompletionReason == "timed_interrupt" {
			if err := emit("\r\n^C\r\n"); err != nil {
				return err
			}
		}
		if len(showExitCode) > 0 && showExitCode[0] {
			if err := emit(fmt.Sprintf("\r\n[exit %d]\r\n", e.ExitCode)); err != nil {
				return err
			}
		} else if e.ExitCode == 0 {
			if err := emit("\r\n\x1b[2m✓ done\x1b[0m\r\n"); err != nil {
				return err
			}
		} else {
			if err := emit("\r\n\x1b[31m✗ failed\x1b[0m\r\n"); err != nil {
				return err
			}
		}
		if e.ExitCode == 0 && item.SourceFile == "" {
			if next, ok := nextWalkthroughDir(cwd, script); ok {
				cwd = next
			}
		}
		advance()
	}
	return bw.Flush()
}

// smoothSourceChunks preserves terminal color sequences while revealing a source
// file in short bursts. A newline ends the current chunk so terminal wrapping
// and line breaks remain faithful to the original source.
func smoothSourceChunks(source string, maxRunes int) []string {
	var chunks []string
	var current strings.Builder
	visible := 0
	flush := func() {
		if current.Len() > 0 {
			chunks = append(chunks, current.String())
			current.Reset()
			visible = 0
		}
	}
	for len(source) > 0 {
		if source[0] == '\x1b' {
			end := strings.IndexByte(source, 'm')
			if end >= 0 {
				current.WriteString(source[:end+1])
				source = source[end+1:]
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(source)
		source = source[size:]
		if r == '\n' {
			current.WriteString("\r\n")
			flush()
			continue
		}
		current.WriteRune(r)
		visible++
		if visible >= maxRunes {
			flush()
		}
	}
	flush()
	return chunks
}

// ExportWalkthroughCast exclusively creates a read-only demo from bound Markdown
// and JSONL, and removes partial output on failure.
func ExportWalkthroughCast(labPath, logPath, output string, showExitCode ...bool) error {
	return ExportWalkthroughCastThemed(labPath, logPath, output, "", showExitCode...)
}

func ExportWalkthroughCastThemed(labPath, logPath, output, theme string, showExitCode ...bool) error {
	return ExportWalkthroughCastPolished(labPath, logPath, output, theme, WalkthroughPresentation{OperationDelay: 700 * time.Millisecond}, showExitCode...)
}

func ExportWalkthroughCastPolished(labPath, logPath, output, theme string, presentation WalkthroughPresentation, showExitCode ...bool) error {
	if err := ValidateHighlightTheme(theme); err != nil {
		return err
	}
	labAbs, _ := filepath.Abs(labPath)
	logAbs, _ := filepath.Abs(logPath)
	outAbs, _ := filepath.Abs(output)
	if outAbs == labAbs || outAbs == logAbs {
		return fmt.Errorf("output must differ from lab and log")
	}
	data, err := os.ReadFile(labPath)
	if err != nil {
		return err
	}
	entries, err := ReadLogs(logPath)
	if err != nil {
		return err
	}
	// Prefer the authored front-matter title when the caller has not supplied one.
	if presentation.Title == "" {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "title:") {
				presentation.Title = strings.Trim(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "title:")), "\"'")
				break
			}
		}
	}
	items, err := ParseWalkthrough(data, entries, logPath)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := WriteWalkthroughCastPolished(f, items, theme, presentation, showExitCode...); err != nil {
		_ = os.Remove(output)
		return err
	}
	return f.Sync()
}

// nextWalkthroughDir intentionally handles only unambiguous standalone cd paths.
// Compound shell commands, variables, and home-directory expansion are not guessed.
func nextWalkthroughDir(current, script string) (string, bool) {
	fields := strings.Fields(strings.TrimSpace(script))
	if len(fields) != 2 || fields[0] != "cd" {
		return "", false
	}
	path := fields[1]
	if strings.ContainsAny(path, "\"'`$;|&\\") || strings.HasPrefix(path, "~") || path == "-" {
		return "", false
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path), true
	}
	if current == "" && (path == ".." || strings.HasPrefix(path, "../")) {
		return "", false
	}
	return filepath.Clean(filepath.Join(current, path)), true
}

// selectWalkthroughItems keeps the full authored walkthrough by default. Demo
// retains only executable steps, their immediately preceding task headings,
// and warnings. It never changes the recorded operations or their order.
func selectWalkthroughItems(items []WalkthroughItem, mode string) ([]WalkthroughItem, error) {
	if mode == "" || mode == "tutorial" {
		return items, nil
	}
	if mode != "demo" {
		return nil, fmt.Errorf("invalid presentation mode %q (use tutorial or demo)", mode)
	}
	keep := make([]bool, len(items))
	lastStep, lastTask := -1, -1
	for i, item := range items {
		switch item.Kind {
		case "step":
			lastStep, lastTask = i, -1
		case "task":
			lastTask = i
		case "warn":
			keep[i] = true
		}
		if item.Record != nil {
			keep[i] = true
			if lastStep >= 0 {
				keep[lastStep] = true
			}
			if lastTask >= 0 {
				keep[lastTask] = true
			}
		}
	}
	selected := make([]WalkthroughItem, 0, len(items))
	for i, item := range items {
		if keep[i] {
			selected = append(selected, item)
		}
	}
	return selected, nil
}

// continuationLines adds a visible continuation prompt after each internal
// command newline, without adding one after the final newline.
func continuationLines(script, continuation string) string {
	return strings.ReplaceAll(strings.TrimSuffix(script, "\n"), "\n", "\n"+continuation) + func() string {
		if strings.HasSuffix(script, "\n") {
			return "\n"
		}
		return ""
	}()
}

// wrapCallout wraps authored callout text within the cast's 100-column viewport.
// Long tokens are split by rune, preserving explicit paragraph breaks.
func wrapCallout(text string, columns int) string {
	var result []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if line == "" {
			result = append(result, "")
			continue
		}
		current := ""
		for _, word := range strings.Fields(line) {
			for utf8.RuneCountInString(word) > columns {
				if current != "" {
					result = append(result, current)
					current = ""
				}
				runes := []rune(word)
				result = append(result, string(runes[:columns]))
				word = string(runes[columns:])
			}
			if word == "" {
				continue
			}
			if current == "" {
				current = word
			} else if utf8.RuneCountInString(current)+1+utf8.RuneCountInString(word) <= columns {
				current += " " + word
			} else {
				result = append(result, current)
				current = word
			}
		}
		if current != "" {
			result = append(result, current)
		}
	}
	return strings.Join(result, "\r\n")
}
