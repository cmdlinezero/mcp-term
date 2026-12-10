# CHANGE-018 — Preserve inline code formatting

Fix walkthrough narration removing literal underscores and asterisks, reported
with `MODEL_PROVIDER` in an exported cast. Protect matched inline code spans
and simplify paired prose emphasis instead of globally deleting punctuation.
No recording, execution or interactive-session changes. The renderer remains
single-line and is not a full CommonMark implementation.

Regression coverage exercises parsing and exported cast text. CHANGE-017B is
not a prerequisite. README updated alongside code.

Suggested commit: `fix(walkthrough): preserve inline code literals (CHANGE-018)`
