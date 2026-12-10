# CHANGE-019 — Markdown paragraph reflow

Prompt: Markdown prose authored at 80 columns produces unwanted blank lines in walkthrough casts.

Join consecutive prose lines before inline rendering; wrap paragraphs to the existing 100-column viewport. Preserve paragraph boundaries, explicit hard breaks and existing structural line handling. Keep CHANGE-018 literal handling. No recording or execution changes. CHANGE-017B remains deferred.

Verification: regression test covers parsed paragraphs, structural boundaries and exported cast text. Run `go test ./...`, `go test -race ./...`, `go vet ./...` and `git diff --check` before acceptance. Lightweight parsing and rune-based wrapping are retained; this is not a full CommonMark parser or Unicode display-width engine.
