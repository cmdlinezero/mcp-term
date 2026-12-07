package internal

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleLab = `---
title: Demo
---
{{< step label="Check" duration="1:00" >}}

` + "```mermaid\nflowchart TD\n A-->B\n```\n" + "```bash {terminal=true file-id=\"old\" cmd-id=\"old-id\" copy=true}\ngo version\n```\n" + "```bash {terminal=true copy=true}\nprintf 'hi' | cat\n```\n" + "{{< /step >}}\n"

func TestLabParseBindRewrite(t *testing.T) {
	commands, err := ParseLab([]byte(sampleLab))
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 2 || commands[0].Step != "Check" {
		t.Fatalf("commands: %#v", commands)
	}
	entries := []CommandLog{{ID: "abc", Command: "go", Args: []string{"version"}}, {ID: "def", Command: "sh", Args: []string{"-c", "printf 'hi' | cat"}}}
	matched, err := BindLab(commands, entries)
	if err != nil {
		t.Fatal(err)
	}
	result, err := RewriteLab([]byte(sampleLab), commands, matched, "/tmp/session.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	got := string(result)
	for _, want := range []string{`file-id="session.jsonl" command-id="abc"`, `file-id="session.jsonl" command-id="def"`, `copy=true`, `flowchart TD`, `{{< /step >}}`} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, `cmd-id=`) || strings.Contains(got, `file-id="old"`) {
		t.Fatal("legacy attributes remain")
	}
}

func TestLabRejectsUnclosedAndUnmatched(t *testing.T) {
	if _, err := ParseLab([]byte("```bash {terminal=true}\necho hi\n")); err == nil {
		t.Fatal("expected unclosed fence error")
	}
	commands, _ := ParseLab([]byte(sampleLab))
	if _, err := BindLab(commands, []CommandLog{{ID: "x", Command: "go", Args: []string{"version"}}}); err == nil {
		t.Fatal("expected missing recording")
	}
}

func TestLabWriteExclusive(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "in.md")
	output := filepath.Join(dir, "out.md")
	if err := os.WriteFile(input, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := WriteLabExclusive(input, input, []byte("bad")); err == nil {
		t.Fatal("overwrote input")
	}
	if err := WriteLabExclusive(input, output, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := WriteLabExclusive(input, output, []byte("bad")); err == nil {
		t.Fatal("overwrote output")
	}
}

func TestLabExecuteRecordsShellScript(t *testing.T) {
	dir := t.TempDir()
	logger, err := OpenLogger(filepath.Join(dir, "session.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	commands := []LabCommand{{Script: "printf 'hello' | cat", Line: 1}}
	entries, err := ExecuteLab(context.Background(), commands, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Stdout != "hello" || entries[0].ExitCode != 0 {
		t.Fatalf("unexpected entries: %#v", entries)
	}
	saved, err := ReadLogs(filepath.Join(dir, "session.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].ID != entries[0].ID {
		t.Fatal("missing persisted execution ID")
	}
}

func TestLabIndentedDockerFenceMatchesAndPreservesText(t *testing.T) {
	original := "    ```bash {terminal=true file-id=\"docker-tar-1\" cmd-id=\"old\" copy=true}\n    docker version \n    ```\n"
	commands, err := ParseLab([]byte(original))
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 1 || commands[0].Script != "docker version" {
		t.Fatalf("unexpected parsed command: %#v", commands)
	}
	matched, err := BindLab(commands, []CommandLog{{ID: "actual-id", Command: "docker", Args: []string{"version"}}})
	if err != nil {
		t.Fatal(err)
	}
	rewritten, err := RewriteLab([]byte(original), commands, matched, "session.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rewritten), "    docker version \n") {
		t.Fatal("command text was changed")
	}
	if !strings.Contains(string(rewritten), `command-id="actual-id"`) {
		t.Fatal("missing execution id")
	}
}

func TestLabMultilineIndentNormalization(t *testing.T) {
	input := "    ```bash {terminal=true}\n    printf 'hi' |\n      cat\n    ```\n"
	commands, err := ParseLab([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := commands[0].Script, "printf 'hi' |\n  cat"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestLabExecuteRecordsFailuresAndContinues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "run.jsonl")
	logger, err := OpenLogger(path)
	if err != nil {
		t.Fatal(err)
	}
	commands := []LabCommand{
		{Script: "printf first", Line: 1},
		{Script: "printf failure >&2; exit 7", Line: 5},
		{Script: "printf last", Line: 9},
	}
	entries, err := ExecuteLab(context.Background(), commands, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 || entries[0].Stdout != "first" || entries[1].ExitCode != 7 || entries[1].Stderr != "failure" || entries[2].Stdout != "last" {
		t.Fatalf("unexpected entries: %#v", entries)
	}
	saved, err := ReadLogs(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 3 {
		t.Fatalf("expected 3 saved entries, got %d", len(saved))
	}
	for i, e := range saved {
		if e.ID == "" || e.ID != entries[i].ID {
			t.Fatalf("entry %d missing ID", i)
		}
	}
}

func TestLab009FenceStylesAndCanonicalRewrite(t *testing.T) {
	input := "```bash terminal=true copy=true\necho hi\n```\n```sh {terminal=\"true\" file-id=\"stale\" copy=\"true\"}\nprintf ok\n```\n```go {terminal=\"true\" file=\"main.go\" copy=\"true\"}\npackage main\n```\n"
	commands, err := ParseLab([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 3 || commands[2].File != "main.go" {
		t.Fatalf("commands: %#v", commands)
	}
	matched := []CommandLog{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	rewritten, err := RewriteLab([]byte(input), commands, matched, "record.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	got := string(rewritten)
	for _, want := range []string{"```bash {terminal=true", "```sh {terminal=\"true\"", "```go {terminal=\"true\"", `file-id="record.jsonl" command-id="c"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, `file-id="stale"`) {
		t.Fatal("stale binding retained")
	}
}

func TestLab009SourceWriteAndWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	logger, err := OpenLogger(filepath.Join(dir, "records.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	commands := []LabCommand{{Script: "mkdir demo", Line: 1}, {Script: "cd demo", Line: 2}, {Script: "package main", File: "main.go", Language: "go", Line: 3}, {Script: "cat main.go", Line: 4}, {Script: "package changed", File: "main.go", Language: "go", Line: 5}}
	records, err := ExecuteLab(context.Background(), commands, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	if len(records) != 5 || records[3].Stdout != "package main\n" || records[4].ExitCode == 0 {
		t.Fatalf("unexpected records: %#v", records)
	}
	data, err := os.ReadFile(filepath.Join(dir, "demo", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "package main\n" {
		t.Fatalf("file contents: %q", data)
	}
	matched, err := BindLab(commands, records)
	if err != nil || len(matched) != 5 {
		t.Fatalf("bind: %v", err)
	}
}

func TestLab009RejectsMissingSourceDestination(t *testing.T) {
	if _, err := ParseLab([]byte("```go {terminal=\"true\"}\npackage main\n```\n")); err == nil {
		t.Fatal("expected missing destination")
	}
}

func TestLab009SourceWalkthrough(t *testing.T) {
	input := "```go {terminal=\"true\" file=\"main.go\"}\npackage main\n```\n"
	commands, err := ParseLab([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	entry := newLabRecord("sh", []string{"-c", sourceScript(commands[0])}, time.Now(), 0, "", "")
	bound, err := RewriteLab([]byte(input), commands, []CommandLog{entry}, "record.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	items, err := ParseWalkthrough(bound, []CommandLog{entry}, "record.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Record == nil {
		t.Fatalf("walkthrough items: %#v", items)
	}
}

func TestLab016FileAttributeDispatch(t *testing.T) {
	input := "```markdown {file=\"README.md\"}\n# Docs\n```\n```yaml {file=\"config.yaml\"}\nport: 8080\n```\n```bash {file=\"setup.sh\" terminal=true overwrite=true}\nexit 99\n```\n```sh {terminal=true}\nprintf ok\n```\n```go\npackage ignored\n```\n"
	commands, err := ParseLab([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 4 {
		t.Fatalf("commands: %#v", commands)
	}
	root := t.TempDir()
	var records []CommandLog
	for i, want := range []string{"README.md", "config.yaml", "setup.sh", ""} {
		c := commands[i]
		if c.File != want {
			t.Fatalf("file = %q, want %q", c.File, want)
		}
		var record CommandLog
		if want != "" {
			record = writeSource(c, root, root)
			data, err := os.ReadFile(filepath.Join(root, want))
			if err != nil || string(data) != c.Script+"\n" {
				t.Fatalf("file %s: %q, %v", want, data, err)
			}
		} else {
			record = executeLabShell(context.Background(), c.Script, root)
		}
		if record.ExitCode != 0 {
			t.Fatalf("record: %#v", record)
		}
		records = append(records, record)
	}
	if !commands[2].Overwrite || records[3].Stdout != "ok" {
		t.Fatal("overwrite or shell dispatch failed")
	}
	matched, err := BindLab(commands, records)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := RewriteLab([]byte(input), commands, matched, "record.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	items, err := ParseWalkthrough(bound, records, "record.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Fatalf("items: %#v", items)
	}
	for i, item := range items {
		if item.SourceFile != commands[i].File {
			t.Fatalf("item: %#v", item)
		}
	}
}
