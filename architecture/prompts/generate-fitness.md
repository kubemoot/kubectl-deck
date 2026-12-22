# Generate a kubectl deck architecture fitness function

> This prompt generates the executable half of deck's own architecture: one deterministic fitness function
> for one rule in `architecture/adl/`. It is published as provenance. The rule, its trees and the library are
> written by the maintainers and never generated. Give this prompt and a rule id to a fresh AI code-generation
> session in the root of the repository, and review the diff as you would any code. No model runs in CI: CI runs
> what this prompt wrote.
>
> The pattern is the one in the Architecture as Code book's Make the Grade repository: `adl/`, then this prompt,
> then `fitness/`. deck's functions are all deterministic scripts, because they
> run on every pull request.

## One rule, by id

You are given one rule id. Write `architecture/fitness/<id>.sh` and nothing else.

Never write `architecture/fixtures/`, `architecture/healthy/`, `architecture/fitness/lib/` or `architecture/verify/`.
The trees under `fixtures/` and `healthy/` belong to the rule: a person writes them with it, and they judge your
function, so a generator that wrote them would grade itself. The library and the checks are hand-written for the
same reason. Never change `architecture/adl/` or this prompt.

Read the rule's component in `architecture/adl/` (its `DESCRIPTION`, its `#` reasons, its `DEFINE ... AS` lines and
every statement that names the id), `architecture/adl/sources.adl`, and the library catalog below. Do not read
`fixtures/` or `healthy/`: the function checks the rule, and one written to fit its trees checks the trees.

## The rule's form

A statement starts at column 0, and an indented line continues it. A rule is a headline and its cases:

- `NEVER [<id>] ...`, `ASSERT [<id>] ...` or `WHEN [<id>] ... THEN ...`: the headline, the decision in one sentence.
- `NEVER [<id>/<case>] ...`: one way to break the rule. Your function fails this case when it finds it.
- `ASSERT [<id>/<case>] ...`: what must hold, or what is allowed. A requirement ("exists", "exactly one") fails its
  case when it does not hold; an allowance ("is allowed", "is not a call") is honored, so your function never fails
  on it.
- `WHEN <state> THEN [<id>/<case>] ...`: a boundary, such as a tree with nothing to read.
- `DEFINE <KIND> <name> AS <value>`: a name the cases use, such as the paths a case speaks of or the names it lists.

The case lines are the whole contract. They say, in words, what counts; the function holds the patterns.

## The function

```bash
#!/usr/bin/env bash
# Rule: <id>
# ADL: <the headline from its keyword on (NEVER [<id>] ...), its indented lines joined to it by one space, copied exactly>
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: <one line: the readers it uses and the tools that judge their evidence>
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init <id> "${1:-}"
<one block per case, in the order of the rule>
arch_done
```

- The first argument is the root to check (default: the repository). Exit 0 when the rule holds, 1 on a violation.
- Read evidence only through the readers of the library. Judge it with `grep`, `awk` or `sed`; no Python. Read a list a case names (a set of paths, names or functions) with `arch_define`, never by copying it into the function.
- One block per case, headed by a comment that names the case id. A case that can fail reports each finding with
  `arch_fail <case> "<what and where>"`, so the line reads `FAIL [<id>/<case>] ...`. An allowance is honored in the
  block of the case it narrows, and its comment names the allowance's case id too. Every case id of the rule
  appears in the function.
- A tree that breaks one case fails that case and no other. When a case says another case is not judged (a tree
  with nothing to read), skip that case's block.
- A reader that exits 1 had nothing to read. What that means is the rule's: a `WHEN` case says it. When no case
  says it, the function fails the case it was reading for, naming what was missing; it never passes vacuously.
- Deterministic: no network except what the rule needs, no model, no clock, the same answer on the same tree. Under `pipefail`, never pipe into `grep -q`:
  it stops reading at the first match, the writer dies of SIGPIPE, and the pipeline fails at random on a file that
  matches. Count (`grep -c`) or test a variable instead.
- Be fast: a function finishes in a few seconds on the full repository, because CI runs every function on every tree. Call each reader once and keep its output in a variable; judge that text with one `grep` or `awk` pass per question. Never call a reader, or start a new process, once per file, per line or per name of a list in a loop; fold a list into one regular expression or one `awk` pass.
- Keep each function under cyclomatic complexity 10; push a repeated step into a small shell function of its own.
- shellcheck passes on it with no finding at any severity, style and info included.

## When a case reads two ways

Stop and write no function. Report the question, naming the case and the two readings, and the tree that would tell
them apart. The maintainers answer it with a new case line and its tree in the rule, and you are asked again. Never
pick a reading and never ask for the answer to be put in this prompt.

## The library

`fitness/lib/` is hand-written and tested. A reader returns evidence and never a verdict: it prints lines, each
`./path:line:text`, or a JSON object, never calls `arch_fail`, and exits 0 when its source held something to read
(even when no line matched) and 1 when it held nothing. A pattern is an extended regular expression (`grep -E`),
matched without regard to letter case against the text of a line, never its path; with no pattern every line is
printed. A reader never reads `.git`, the `architecture` directory at the root or build output, and the Go readers skip the release tools (`hack`, `internal/krewtmpl`).
Call a reader in the main shell or in `$(...)`: a failure reported from a subshell still counts.

| Signature | What it does |
|---|---|
| `arch_init <id> [root]` | enter root; load `ADL_LINE` (the headline) and `ARCH_CASES` (the case ids) |
| `arch_fail [case] <message>` | report a violation; a first word that is a case id names the case |
| `arch_done` | exit 1 when any violation was reported, else print PASS |
| `arch_define <name>` | the value of the rule's `DEFINE <KIND> <name> AS <value>` line, so a list a case names is read from the rule |
| `arch_path_re <name>` | a regular expression matching the paths of a `DEFINE PATH` (files, or any file under a folder) |
| `arch_in <regex>`, `arch_out <regex>` | keep the evidence lines (on standard input) whose path matches, or does not match |
| `arch_read_go_code [pattern]` | source `go-code`: lines of every Go source of the shipped program that is not a test, as `./path:line:text` |
| `arch_read_go_functions [pattern]` | source `go-functions`: the same lines as `./path:line:[function] text`, so a rule can ask what a function calls and in what order |

## How the function is accepted

The checks in `verify/` judge the function, and none compares its text with another:

1. Traceability by case: it names its rule, quotes the headline, and names every case id. shellcheck reports nothing on it.
2. Right reason: on every tree under `fixtures/<id>/`, named `<case>` or `<case>.<variant>`, it exits 1 and fails
   that case and no other.
3. Healthy: it passes `healthy/<id>/base/`, every allowed tree under `healthy/<id>/`, and the repository.
4. Agreement, when the rule changes: a second fresh session generates the function again, and `verify/agree.sh`
   runs both on every tree, on main and on the last twenty merges of main. A disagreement on any tree is a case
   nobody wrote down; it goes into the rule, never into this prompt.

## Engines: the adoption test

Do not build what exists. A function is a thin caller of an engine where one fits:

| Rule shape | Engine |
|---|---|
| Go package dependency rules | depguard in golangci-lint for imports, which `.golangci.yml` already holds while code is typed; the rule's function repeats it from the source so a rule never depends on a linter setting |
| Everything else | a small script over the readers, judged with `grep` and `awk` |

Evidence comes from the readers of the library catalog above, one per source of `adl/sources.adl`. Name the engine in the function's opening comment. Use `grep`, `awk` and `sed` only; no Python.

## The trees

The trees belong to the rule. A person writes them with its case lines, and you read none of them and write none of them:

- `fixtures/<id>/<case>/` or `fixtures/<id>/<case>.<variant>/` breaks one case of the rule. A tree is used as the root, or holds
  a `setup.sh` that builds the root (a git history for a rule about a pull request, its base commit in `.arch-base`).
- `healthy/<id>/base/` is a healthy tree (every tree also holds a `go.mod`, so the repository's own build ignores it), and `healthy/<id>/<case>.<variant>/` shows an `ASSERT` case holding: an allowance, a
  near miss. Each tree is the base plus one change.

## Punctuation

ASCII only in every file, and in every filename (letters, digits, hyphen, underscore, period). Never an
em dash (U+2014) or an en dash (U+2013). No names of any particular install. US English.

## Provenance

The functions in this repository were written by an AI coding agent from this prompt and reviewed by
the maintainers. When a rule changes, change its case lines and its trees together, then regenerate its function from
this prompt in two fresh sessions and run `verify/agree.sh` on the two. When they disagree, the rule gains the case that
was missing; a function body or a pattern is never pinned in this prompt or in the rule. A hand edit to a generated file is overwritten and is rejected in review.
