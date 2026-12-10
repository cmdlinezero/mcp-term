# TermCast MCP

[![Go](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Record once. Replay anywhere.**

## See TermCast MCP in action

![TermCast MCP: Markdown to GIF](screenshots/mcp-term-self-demo.gif)

The [self-demonstrating walkthrough](examples/mcp-term-self-demo.md) records
commands to JSONL, binds Markdown to the recording, exports an asciinema cast
with the `github-dark` theme, and converts it to a GIF with `agg`.

From the repository root, with `./mcp-term`, `python3`, and `agg` available:

```bash
./mcp-term lab-import \
  --input examples/mcp-term-self-demo.md \
  --log mcp-term-self-demo.jsonl \
  --output mcp-term-self-demo-bound.md

./mcp-term export-asciinema \
  --lab mcp-term-self-demo-bound.md \
  --log mcp-term-self-demo.jsonl \
  --output mcp-term-self-demo.cast \
  --presentation tutorial \
  --theme github-dark \
  --source-reveal smooth

agg --font-size 64 mcp-term-self-demo.cast screenshots/mcp-term-self-demo.gif
```

**Warning:** `lab-import` executes the Markdown's terminal commands. Review
it before running. The example writes into `termcast-demo/`; remove that
folder before rerunning if you want a fresh demonstration. The GIF is generated
locally and should be committed under `screenshots/`.

TermCast MCP is a Go Model Context Protocol (MCP) stdio terminal server. Its `mcp-term` executable runs commands, captures stdout, stderr, exit status and duration in append-only JSONL, and supports both command re-execution and read-only asciinema-compatible playback export.

**Repository:** https://github.com/cmdlinezero/mcp-term

## Requirements

- Go 1.23+
- Network access once to download `github.com/spf13/cobra` (and its dependencies)

## Recording, binding, and walkthrough file flow

**Binding requires a populated JSONL recording.** Its records must contain the
terminal commands referenced in the source Markdown, in matching order. An
empty or unrelated JSONL file cannot be bound. Binding and cast export never
execute commands; generating a new recording **does execute** the lab.

| Artifact | Source | Purpose |
| --- | --- | --- |
| `import-export.md` | Author | Original Markdown lab with `terminal=true` blocks |
| `docker-lab.jsonl` | `mcp-term` execution / `lab-import` | Command results and execution IDs |
| `import-export-bound.md` | `dejavu bind` via MCP `bind_lab`, or `mcp-term lab-import --bind-only` | Author-editable Markdown referencing JSONL records |
| `import-export.cast` | `mcp-term export-asciinema` | Read-only narrated terminal walkthrough |

```mermaid
sequenceDiagram
    autonumber
    actor Author
    participant MD as Markdown lab
    participant MT as mcp-term
    participant LOG as JSONL recording
    participant DV as DejaVu
    participant BMD as Bound Markdown
    participant CAST as Asciicast
    Author->>MD: Author terminal commands and explanations
    alt No compatible JSONL recording
        Author->>MT: lab-import --input lab.md --log recording.jsonl
        MT->>MD: Read terminal blocks
        Note over MT: Execute commands (may have side effects)
        MT->>LOG: Write execution results and IDs
    else Compatible JSONL already exists
        Note over LOG: Reuse recording without execution
    end
    Author->>DV: bind --input lab.md --log recording.jsonl --output bound.md
    DV->>MT: MCP bind_lab
    MT->>LOG: Match commands in recording order
    alt Command missing or out of order
        MT-->>DV: Error with Markdown line number
        DV-->>Author: Correct input or generate compatible recording
    else All terminal commands match
        MT-->>DV: Bound Markdown
        DV->>BMD: Write bound.md
        Author->>BMD: Edit walkthrough narration
        Author->>MT: export-asciinema --lab bound.md --log recording.jsonl
        MT->>LOG: Read recorded results (no execution)
        MT->>CAST: Write guided playback
    end
```

If the recording is missing, generate it in a trusted environment:

```sh
/absolute/path/to/mcp-term lab-import \
  --input test/import-export.md \
  --log /absolute/path/to/docker-lab.jsonl
```

**Caution:** `lab-import` executes commands and may have side effects. Review
the lab first. Use a new output filename for a new recording.

Bind the existing recording through DejaVu (read-only):

```sh
dejavu bind \
  --mcp-term /absolute/path/to/mcp-term \
  --input test/import-export.md \
  --log /absolute/path/to/docker-lab.jsonl \
  --output test/import-export-bound.md
```

Then edit the bound Markdown's narration and export a read-only walkthrough:

```sh
/absolute/path/to/mcp-term export-asciinema \
  --lab test/import-export-bound.md \
  --log /absolute/path/to/docker-lab.jsonl \
  --output import-export.cast
asciinema play import-export.cast
```

The bound Markdown preserves the instructional text and adds `command-id` and
`file-id` references to terminal blocks. Preserve the recorded command text
when editing: the exporter rejects mismatches. Missing or out-of-order
recordings produce binding errors rather than silently executing commands.
Output files must not already exist.

## Build and test

```sh
go mod tidy
go test ./...
go build -o mcp-term .
```

## Architecture

```text
MCP client (e.g. DejaVu)
        | JSON-RPC over stdio
        v
   mcp-term serve
        | run_command
        v
   Command execution --> session.jsonl
                             |         |
                             |         +--> export-asciinema --> session.cast --> asciinema play
                             +--> replay (re-executes commands)
```

## Usage

```sh
./mcp-term serve --log session.jsonl
./mcp-term replay --log session.jsonl --output replay-session.jsonl
git diff --no-index session.jsonl replay-session.jsonl || true
```

The replay output must not exist already. Each replayed command receives a fresh execution ID and timestamp, so raw logs will differ even if command output matches. For meaningful comparisons, normalize the `id`, `timestamp`, and `duration` fields first.

## Recording format

Each JSONL line is a separate execution record. For example:

```json
{"id":"04e824b195011ad7","timestamp":"2026-11-12T10:49:11.675009Z","command":"go","args":["version"],"stdout":"go version go1.26.7 darwin/arm64\n","stderr":"","exit_code":0,"duration":"43.408ms"}
```

Execution IDs are generated for each run, including repeated identical commands. A Markdown lab or other client can reference an existing record using its JSONL filename and `id`; the read-only exporter does not depend on the source of the recording.

## MCP client configuration

Example configuration (adapt the key structure to your MCP client):

```json
{
  "mcpServers": {
    "terminal-runner": {
      "command": "/absolute/path/to/mcp-term",
      "args": ["serve", "--log", "/absolute/path/to/session.jsonl"]
    }
  }
}
```

The server accepts one JSON-RPC message per line on stdin and writes responses to stdout. It supports `initialize`, `notifications/initialized`, `ping`, `tools/list`, and `tools/call`. Diagnostics and replay summaries go to stderr.

## Tool call example

```json
{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"run_command","arguments":{"command":"go","args":["version"]}}}
```

The tool response contains the JSON-serialized command record as text content. Execution errors are logged and reported using `isError` rather than crashing the server.

## Security and reproducibility

**This server is not a sandbox.** Anyone allowed to invoke `run_command` can run programs with the server process's OS privileges. Use only in a trusted, isolated environment (e.g. a disposable container or VM with limited filesystem access and no secrets). Direct `os/exec` invocation does not implicitly run a shell, but commands can still launch shells themselves. The default per-command timeout is 30 seconds, and each captured stream is limited to 1 MiB. Output truncation is not currently indicated in the log. Child processes may outlive the parent on some platforms.

Replay repeats the command and arguments, not a complete snapshot of environment, working directory, filesystem, network, or dependencies. Therefore identical output is not guaranteed. Command output and arguments may contain secrets; JSONL logs are created with mode 0600 on Unix-like systems.

## Read-only terminal playback export (CHANGE-005A)

Export an existing mcp-term JSONL recording to asciicast v2 without re-executing commands:

```sh
./mcp-term export-asciinema --log session.jsonl --output session.cast
asciinema play session.cast
```

The output file must not already exist. Export rejects duplicate execution IDs,
invalid timestamps/durations, and malformed JSONL. The exported cast includes
recorded command lines, stdout, stderr, and exit codes. It uses bounded delays
between commands, but **cannot reconstruct per-byte timing or stdout/stderr
interleaving**, because the canonical JSONL records contain only aggregated
streams and command-level timestamps. The export does not run commands.

`mcp-term replay` is a different, potentially side-effecting operation: it
**re-executes** recorded commands. Only use it with trusted, safe recordings.

## Testing

```sh
go test ./...
go test -race ./...
go vet ./...
```

## Google Cloud Build and releases (CHANGE-006)

The repository uses a Google Cloud Build trigger for commits to `main`, not
GitHub Actions. Configure the existing trigger in Google Cloud to use the
repository's `cloudbuild.yaml` (configuration type: Cloud Build configuration
file). The trigger itself, its branch filter and service account are managed
in Google Cloud, not in this repository.

Cloud Build runs `go test ./...`, `go test -race ./...`, `go vet ./...`, and
`go build` sequentially using Go 1.23, matching `go.mod`. It requires access
to download the Go module dependencies; the compiled binary is a temporary
build output, not a published artifact. The build must pass before a release
is tagged. Local verification remains:

```sh
go test ./...
go test -race ./...
go vet ./...
git diff --check
```

The Go module is `github.com/cmdlinezero/mcp-term`. The initial intended
version is `v0.1.0`; **do not create the tag until the CHANGE-006 commit is
pushed to `main` and its Cloud Build succeeds**. From a clean checkout of the
verified commit:

```sh
git switch main
git pull --ff-only
git status --short
git log -1 --oneline
# Confirm the commit above is the commit that passed Cloud Build.
git tag -a v0.1.0 -m "TermCast MCP v0.1.0 — initial release (CHANGE-005A through CHANGE-006)"
git push origin v0.1.0
```

Tags are annotated and pushed manually; Cloud Build does not tag or publish
releases. Do not reuse or move a published version tag.

## Markdown lab ingestion (CHANGE-005B)

`lab-import` is an optional adapter for Hugo-style Markdown labs. It finds
fences with `file="path"` or `bash`/`sh` fences with `terminal=true` (including those inside `{{< step >}}`
shortcodes), leaves other Markdown unchanged, and replaces legacy `cmd-id`
attributes with real `command-id` values from JSONL execution records.

**Execute and record (default):**

```sh
./mcp-term lab-import --input import-export.md --log docker-lab.jsonl
```

A nonempty `file="path"` attribute takes precedence over the language and
`terminal` attributes: the fence body is written to a workspace-relative file,
not executed. Existing files require `overwrite=true`. For example,
` ```markdown {file="README.md"} ` writes documentation without `terminal=true`.

The importer processes file writes and `terminal=true` `bash`/`sh` fences in document order
through the canonical executor and writes a **new** JSONL recording. It records
stdout, stderr, exit status, duration and execution ID, including failures.
Nonzero exits do not prevent subsequent fences from running; after recording all
commands, the CLI returns an error if any command exited nonzero. The JSONL
output must not already exist; use a fresh path for each run.

**Also generate bound Markdown (optional):**

```sh
./mcp-term lab-import --input import-export.md --log docker-lab.jsonl \
  --output import-export-bound.md
```

The original Markdown is never modified. The generated copy updates only
terminal fence opening lines to reference the new JSONL IDs; the output file
must not already exist.

**Bind existing recordings without execution (optional):**

```sh
./mcp-term lab-import --input import-export.md --log docker-lab.jsonl \
  --output import-export-bound.md --bind-only
```

This matches commands **in order** against existing recordings, failing if a
match is absent. `--bind-only` requires `--output` and never executes commands.

Execution uses `sh -c` for each terminal fence to support pipes, redirects,
and shell quoting. This is **not sandboxed**: scripts run with the current
process permissions and can modify files, access secrets or delete resources.
Review the lab and use an appropriate disposable test environment. Markdown
is an optional adapter; direct MCP tool calls remain supported.

The generated Markdown contains references such as:

````markdown
```bash {terminal=true copy=true file-id="session.jsonl" command-id="04e824b195011ad7"}
go version
```
````

`file-id` is the JSONL filename, not a stable lab ID. `command-id` is the
actual JSONL record `id`, not the old `cmd-id`. Keep the referenced JSONL file
available to the Markdown renderer. The importer does not implement a renderer.

### Lab authoring conventions

Follow these conventions to keep Markdown labs explicit, repeatable and easy
to test and troubleshoot.

- **Directory changes:** Use a standalone `cd path` terminal fence. The importer
  recognises a standalone `cd` and updates the working directory for subsequent
  commands and file writes. Use directory names without spaces for this form.
- **Command chaining:** Use `&&` for related operations within a single fence.
  Do not combine `cd` with other commands when the directory change needs to
  persist. A compound command runs in a separate shell and does not update
  the importer's working directory.
- **Shell state:** Each ordinary terminal fence runs in a separate `sh -c`
  process. Environment variables, shell functions and virtual environment
  activation do not persist across fences. Use explicit executable paths such
  as `.venv/bin/python` or `.venv/bin/pip`. Prefer POSIX shell syntax.
- **File creation (CHANGE-016):** Use `file="path"` with any fence language.
  Paths are resolved relative to the current lab working directory, subject
  to workspace restrictions. The language identifies the content, not the
  action. A file destination takes precedence over `terminal=true`.
- **Shell execution:** Use `bash` or `sh` fences with `terminal=true` and no
  `file` attribute. Ordinary unmarked fences remain illustrative examples.
- **File replacement:** Specify `overwrite=true` explicitly when an existing
  file should be replaced. Do not enable overwrite unless intended.

#### Example: Python project setup

````markdown
```bash {terminal=true}
mkdir -p 02-adk-python-rag-agent
```

```bash {terminal=true}
cd 02-adk-python-rag-agent
```

```bash {terminal=true}
python -m venv .venv && .venv/bin/python -m pip install "google-adk>=2.0.0" litellm
```

```markdown {file="README.md"}
# ADK Python RAG agent

Project documentation.
```

```python {file="agent.py"}
print("Hello from the agent")
```

```bash {terminal=true}
.venv/bin/python agent.py
```
````

Both files are written in `02-adk-python-rag-agent`. The standalone `cd`
keeps the working directory transition explicit in the lab and its recording.
For repeat runs, use a fresh workspace or explicitly allow replacement of
files that are intended to be regenerated.

Avoid the following form when later fences depend on the directory change:

```sh
cd 02-adk-python-rag-agent && python -m venv .venv
```

This is valid shell syntax, but the directory change is local to that shell
process and is not retained by the importer for subsequent file writes.

### Automated end-to-end regression (CHANGE-005C)

`go test ./...` includes CLI-level integration tests for Markdown command
execution, JSONL recording integrity, bound Markdown references, read-only
binding, asciicast v2 export, nonzero exit handling and overwrite protection.
The tests run short POSIX shell commands in temporary directories; no Docker
daemon or network access is required. On systems without `/bin/sh`, the
shell-dependent tests skip.

```sh
go test ./...
go test -race ./...
go vet ./...
git diff --check
```

## Markdown-authored walkthrough export (CHANGE-007)

Use a bound Markdown lab as the **presentation source** and an existing JSONL
recording as the **execution-result source**:

```sh
./mcp-term export-asciinema --lab test/import-export-bound.md --log docker-lab.jsonl --output docker-lab-demo.cast
asciinema play docker-lab-demo.cast
```

The `--lab` option is optional. Without it, the original JSONL-only cast export
is unchanged. With it, Markdown step labels, headings, paragraphs, and list
instructions appear before their associated recorded commands. The exporter
uses each terminal fence's existing `file-id` and `command-id` attributes to
resolve output from the JSONL; command order follows the Markdown, not the log.
Authors may change narration, reorder or omit bound commands, and add notes
without re-executing the lab. The command text inside a bound fence must still
match the recorded command; mismatches fail rather than misrepresent execution.

Nonterminal fenced blocks (such as Mermaid and hints), Hugo shortcodes, and YAML
front matter are omitted. This is a plain-terminal interpretation, not a full
Markdown renderer. Inline code spans preserve literal characters such as
underscores and asterisks (for example, `MODEL_PROVIDER` and `__init__`);
ordinary identifiers also retain underscores. Paired prose emphasis markers
are simplified. Consecutive prose lines are joined into paragraphs and wrapped
to the 100-column walkthrough viewport. Blank lines separate paragraphs; two
trailing spaces or a trailing backslash preserve explicit hard breaks. Headings,
list lines, table lines and fenced blocks remain separate. The cast is read-only; no commands are executed. Output is
created exclusively and existing files are never overwritten.

Exit-code markers are omitted from both raw and lab-aware casts by default. Use `--show-exit-code` with `export-asciinema` to display them when demonstrating failures.

### CHANGE-010: Built-in walkthrough syntax themes

Use `--theme dracula`, `--theme monokai`, or `--theme github-dark` with
`export-asciinema --lab bound.md` to color command input and Go source-file
blocks in the exported asciicast. Recorded stdout/stderr is left unchanged.
The default is plain (backward-compatible); `--no-highlight` forces plain
output even when a theme is specified. The theme applies only to bound
Markdown walkthrough export, not JSONL-only export.

```sh
./mcp-term export-asciinema --lab bound.md --log session.jsonl --output demo.cast --theme dracula
./mcp-term export-asciinema --lab bound.md --log session.jsonl --output plain.cast --no-highlight
```


### CHANGE-011: Walkthrough presentation polish

Bound Markdown exports now display source-file writes as `[write file: main.go]`
followed by highlighted source rather than the internal `write-file` command.
Successful, standalone `cd path` commands update subsequent shell prompts when the
path can be determined without guessing. Complex shell expressions do not alter
the displayed directory. Recorded stdout/stderr and JSONL are unchanged.

Use `--operation-delay` to control the pause *between* narration and command
operations (default `700ms`, allowed `0s` through `30s`). Explicit
`typing="35ms"` on a terminal fence still controls character-by-character input.

```sh
./mcp-term export-asciinema --lab bound.md --log session.jsonl \
  --output polished.cast --theme github-dark --operation-delay 1s
```

This option applies only to Markdown-bound walkthrough exports; plain JSONL
exports retain their existing timing. The exported file remains asciinema v2.

### CHANGE-012: Final walkthrough presentation refinements

Markdown-bound asciinema exports include a compact ANSI-compatible heading
(using the Markdown front-matter `title` when available), consistent shell
prompts, and subtle `✓ done` / `✗ failed` indicators based on recorded exit
status. `--show-exit-code` retains explicit numeric `[exit N]` markers instead.
Source writes use concise `── main.go ──` headings rather than internal
`write-file` labels. Recorded stdout/stderr are never modified.

Use `--source-line-delay 100ms` to reveal source files line by line (default
`0s`, immediate). Existing `typing="35ms"` also animates multiline shell
commands, including terminal-correct line breaks. Operation pacing remains
controlled by `--operation-delay`.

```sh
./mcp-term export-asciinema --lab bound.md --log session.jsonl \
  --output polished.cast --theme github-dark --operation-delay 1s \
  --source-line-delay 100ms
```

These are read-only export options. JSONL, recorded outputs, and asciinema v2
compatibility are preserved.

### CHANGE-013: Tutorial and demo presentation modes

Bound walkthrough exports support `--presentation tutorial|demo` (default:
`tutorial`). Tutorial mode preserves the existing narration and recorded
operations and also renders fenced `info`, `warn`, and `hint` callouts with
readable `INFO:`, `WARN:`, and `HINT:` prefixes. When a highlighting theme is
selected, prefixes use green, red, and cyan respectively; without a theme,
the prefixes remain plain text.

Demo mode retains the document title, step labels and task headings that
contain recorded terminal operations, plus the commands, source-file blocks,
recorded output, and warning callouts. It omits explanatory prose, info/hint
callouts, and sections without recorded operations. Existing step shortcodes
and Markdown headings provide the structure; no additional task markers are
required. Playback controls and immutable JSONL are unchanged.

```sh
./mcp-term export-asciinema --lab bound.md --log session.jsonl \
  --output tutorial.cast --presentation tutorial --theme github-dark
./mcp-term export-asciinema --lab bound.md --log session.jsonl \
  --output demo.cast --presentation demo --theme github-dark
```

### GIF-friendly source reveal and framed callouts (CHANGE-014)

Bound Markdown `info`, `warn`, and `hint` fences are presented with clear
printable top and bottom borders. Demo mode still retains warnings only.

For smoother source-code reveal when converting casts with `agg`, use:

```sh
mcp-term export-asciinema --lab tutorial-bound.md --log session.jsonl \
  --output tutorial-smooth.cast --presentation tutorial --theme github-dark \
  --source-reveal smooth
agg tutorial-smooth.cast tutorial-smooth.gif
```

`--source-reveal lines` remains the default and retains the existing
`--source-line-delay` behavior. Smooth mode emits small source chunks with
25ms event spacing; it does not change recorded stdout/stderr or the GIF
renderer frame rate.


## Per-fence execution deadlines (CHANGE-017)

Ordinary shell fences default to a 30-second execution deadline. For slow
operations, specify a positive Go duration up to 24h:

````markdown
```bash {terminal=true timeout="10m"}
.venv/bin/python -m pip install "google-adk>=2.0.0" litellm
```
````

The override applies only to that fence. Commands that finish early return
immediately; exceeding the deadline is a failure (exit code -1). Parent
context cancellation still takes precedence. On supported Unix systems the
shell process group is killed on cancellation; detached processes may escape
that group. Other platforms only guarantee cancellation of the direct process.
File fences do not accept timeout or interrupt attributes. Standalone `cd`
remains an internal directory operation, not a shell subprocess.

Adding `interrupt="ctrl-c"` retains the existing intentional timed-interrupt
mode, rather than a hard deadline. Walkthrough export uses recorded results
and does not execute commands again.

## Timed interruption and planned scripted interactive sessions

> Timed Ctrl-C interruption is implemented on supported Unix platforms.
> Scripted interactive sessions below remain a design proposal.

Some walkthrough commands start a server or enter an interactive prompt and do
not exit on their own. CHANGE-017 will let a trusted lab run these unattended,
stop the process safely, preserve the observed output, and continue with the
next terminal block. The JSONL recording remains the execution evidence;
exporting a bound lab must never re-execute its commands.

### A. Run a server briefly, then stop it

For a server demonstration, request an intentional interrupt after ten seconds:

````markdown
```bash {terminal="true" timeout="10s" interrupt="ctrl-c"}
go run . web -port 8081 webui -api_server_address http://localhost:8081/api api -include_debug_api
```
````

**Behavior:** start the command, capture its output for up to ten
seconds, send Ctrl+C to its process group, wait briefly for shutdown, and
terminate remaining child processes if necessary. A command that exits
normally before the deadline keeps its actual result. A successful planned
interrupt counts as a completed lab step rather than a command failure.
Unexpected early failure, inability to stop the process, or an unrequested
safety timeout must still be reported as errors.

### B. Script a conversation with an interactive program

An interactive agent can wait for a prompt, receive input, and wait for the
next prompt before the lab stops it. The following **proposed** interaction
syntax is illustrative and may be refined during implementation:

````markdown
```bash {terminal="true" interactive="true" timeout="30s" interrupt="ctrl-c" expect-exit="0"}
export MODEL_PROVIDER=ollama
export MODEL_NAME=gemma4:e4b
export OPENAI_BASE_URL=http://localhost:11434/v1
go run .
```

```interaction
wait-for: "User ->"
send: "Hello"
wait-for: "User ->"
timeout: 20s
quit: ctrl-c
```
````

**Proposed sequence:**

1. Launch the program with writable stdin and capture live terminal output.
2. Wait for the first `User ->` prompt; send `Hello` followed by Enter.
3. Capture the agent's response until the next `User ->` prompt appears.
4. Interrupt the process intentionally, clean up its child processes, and
   proceed to the next Markdown command.

The interaction succeeds only if the required prompts are observed within the
configured timeouts and the requested shutdown completes. If the agent never
responds or the prompt does not return, the step fails rather than claiming
success. The `expect-exit="0"` example denotes the intended **logical lab
result**, not a claim that SIGINT makes the underlying process exit with zero.
The recording should preserve the actual termination result separately from
that logical outcome, along with ordered input/output events and timing so a
future cast can reproduce the exchange faithfully.

**Safety:** `lab-import` executes trusted commands with the caller's OS
permissions; these examples are not sandboxed. Interactive scripts may send
sensitive inputs, which could be captured in recordings. Review scripts,
limit credentials and network access, and use disposable environments when
appropriate. CHANGE-017 must also define platform-specific interrupt and
process-tree cleanup behavior before these examples become supported usage.

## License

TermCast MCP is distributed under the [MIT License](LICENSE). Copyright (c) 2026 cmdlinezero contributors. Preserve the copyright and permission notices when redistributing the software.



