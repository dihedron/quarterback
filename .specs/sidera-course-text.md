# Text in courses: regular expressions, YAML out, tables and styled messages

- **Status:** Implemented in 0.9.0 (approved 2026-12-25)
- **Backlog:** B-32 (`re`), B-33 (`format.table`, log styles), B-34 (`yaml.encode`)
- **Spec sections:** core engine §3 (builtins, termination, determinism), §4 (secrets), §11 (output); `sidera-simulate.md` §3 (Unknown); `sidera-preflight.md`

## 1. Goal

Courses handle text that hosts print and text they write to hosts. Three gaps:

- **Reading text.** A course that parses `ss -ltn`, a version banner or a config file has `split` and `find` only. Modules do the parsing in `awk` on the host instead, where it cannot be tested with mocks.
- **Writing YAML.** A course that writes a configuration file in YAML (Patroni, Kubernetes, cloud-init) renders a template by hand, and a quoting slip in a value breaks the file. `yaml.decode` exists. `json.encode` exists. `yaml.encode` does not.
- **Showing results.** A course that reports a list (hosts and versions, findings) logs one line per item with fields. It cannot align columns or mark a line as good or bad.

All three are predeclared builtins. None of them reaches a host, a clock or the environment, and none adds state beyond a per-run cache of compiled patterns that no course can see.

## 2. `re`: regular expressions on RE2

A predeclared module `re`, on Go's `regexp` (RE2 syntax). RE2 runs in time linear in its input, with no backtracking, so a pattern built from host output cannot make a course run forever.

### 2.1 Functions

| Call | Returns |
| --- | --- |
| `re.match(pattern, text)` | A match of the pattern **at the start** of `text`, or `None` |
| `re.search(pattern, text)` | The first match anywhere in `text`, or `None` |
| `re.find_all(pattern, text, n = -1)` | A list of the matches, at most `n` (`-1`: all), left to right, not overlapping |
| `re.split(pattern, text, n = -1)` | A list of the pieces of `text` between matches, at most `n` pieces (`-1`: all) |
| `re.sub(pattern, repl, text, n = -1)` | `text` with the first `n` matches (`-1`: all) replaced by `repl` |
| `re.escape(text)` | `text` with every metacharacter escaped, for a literal inside a pattern |

- `re.match` anchors at the start only, as Python's does. A course anchors at the end with `$`.
- A **match** is a record with these fields:
  - `text`: the matched string;
  - `start` and `end`: its byte offsets in `text`;
  - `groups`: a list of the numbered groups' strings, from group 1, with `None` for a group that did not take part;
  - `named`: a dict of the named groups (`(?P<name>...)`) that took part.
- `re.sub`'s `repl` expands `$1`, `${1}` and `${name}` as Go's `Regexp.Expand` does. `$$` is a literal `$`. There is no function form of `repl`: a course loops over `re.find_all` instead.
- Flags are inline only: `(?i)`, `(?m)`, `(?s)`, `(?U)`. There is no `flags =` argument.
- `text` and `pattern` are strings. Bytes are refused, as elsewhere in courses.

### 2.2 Limits

- A pattern is at most 4096 bytes, and its compiled program at most RE2's default size. A bigger one is an error.
- `text` is at most 16 MiB, as a scriptlet's output is.
- **Step budget.** Each call counts against the thread's step budget (§3): one step for every 64 bytes of `text` that it scans, at least one. `re.find_all` and `re.sub` scan the whole text, and so do `re.search` and `re.split` in the worst case. A loop that searches a big output many times runs out of steps; it never runs forever.
- **Cache.** A pattern is compiled once per run, then cached under its text. The cache holds at most 1024 patterns; beyond that, the oldest one is dropped. It changes no result, only time.

### 2.3 Errors, secrets, Unknown

- A pattern that does not compile is an error, as other builtins' errors are (it fails the task, and `attempt` catches it). The error names the call site and gives RE2's message, which quotes the part of the pattern at fault.
- A **literal** pattern, the first argument being a string literal at the call site, is compiled by `course preflight` too. A bad one is a finding (`sidera-preflight.md`).
- **Secrets.** A `Secret` as pattern, text or `repl` is refused: `re.search: a secret cannot be matched`. A match on a secret would be an oracle that reveals it bit by bit through `if`.
- **Unknown.** A pattern, text or `repl` that is an Unknown, or a string that carries an Unknown's marker (`sidera-simulate.md` §3.2), gives an Unknown with the same origin. A `None` test on it, as in `if re.search(...)`, traps as any Unknown's truth does, and the run reports it.

## 3. `yaml.encode`

`yaml.encode(value, indent = 2)` returns YAML text for `value`. `yaml.decode` reads it back: for every value it accepts, `yaml.decode(yaml.encode(v)) == v`.

- **Values:**
  - `None`, booleans, integers, floats, strings, lists, tuples and dicts are accepted;
  - structs and records are encoded as mappings of their fields, as `json.encode` does;
  - dict keys must be strings: any other key is an error;
  - NaN and the infinities are refused, as `yaml.decode` refuses them;
  - any other type (a host, a function, an Outcome) fails and names the type.
- **The same data gives the same text:**
  - mapping keys are sorted;
  - strings are quoted whenever YAML would read them as another type (`"yes"`, `"1.0"`, `"null"`, `"~"`, a leading `-` or `:`), so they decode as strings;
  - long strings are never folded, and a string with newlines is written as a literal block (`|`);
  - there are no anchors, aliases, tags or comments;
  - the text ends with one newline.
  A second run with the same data writes the same file, so `file.content` reports no change.
- `indent` is 2 or 4. The text is at most 4 MiB, the size `yaml.decode` reads.
- **Secrets.** A value that holds a `Secret` gives a `Secret`, as `template.render` does. The text is made when an operation uses it (`file.content(secret_data = ...)`), and is never logged. A `data =` argument refuses it, as today.
- **Unknown.** A value that holds an Unknown gives an Unknown, with the origin of the first one found in key order.

`json.encode` is not changed.

## 4. Tables and styled messages

### 4.1 `format.table`

A predeclared module `format`, with one function:

```python
format.table(rows, header = None, align = None)
```

It returns a string: the rows as aligned columns, two spaces apart, with no trailing spaces, one line per row, each line ending with a newline. With `header`, the first line is the header, and the second is a rule of `-` as wide as each column.

- `rows` is a list of lists or tuples. Every row has the length of the header, or of the first row when there is no header; any other length fails and names the row's index.
- **Cells:**
  - a string is a cell as it is;
  - `None` is an empty cell;
  - any other value is formatted as `str()` formats it;
  - a newline or a tab inside a cell is an error. A table is one line per row, and a tab would break the alignment.
- **Width** is display width: a wide East Asian character counts as two columns (`golang.org/x/text/width`), and a combining mark as none.
- `align` is a list of `"left"` and `"right"`, one per column. The default is `"left"` for every column.
- At most 10,000 rows and 64 columns, and a result of at most 4 MiB.
- A secret in a cell is refused. An Unknown in a cell gives an Unknown.

A course shows a table by logging it: `log.info(format.table(...))`. The `human` output prints a message of several lines with its lines indented, as it does today.

### 4.2 Styles on log messages

`log.debug`, `log.info` and `log.warn` take a new keyword, `style`:

```python
log.info("all hosts pass", style = "ok")
log.warn("%d findings" % n, style = "error")
```

- `style` is `"ok"`, `"warn"`, `"error"` or `"em"`. Any other value is an error. A course names a style, never a colour or an escape sequence.
- `style` becomes a reserved field name, as `level`, `msg` and `site` are.
- A style changes how the message looks, not what it is: `style = "error"` on `log.info` neither fails the run nor counts as a warning.
- **Rendering:**
  - The event carries `style` as an attribute. `plain` and `json` print it as a field.
  - `human` paints the message: `ok` in green, `warn` in yellow, `error` in red, `em` in bold. It paints nothing when colour is off: `NO_COLOR` is set, `TERM=dumb`, or the output is not a terminal, exactly as for its own colours.
- The text of a message is filtered as now (`safe`): control characters print as escapes, so neither a course nor host output inside a table can send escape sequences to the terminal.
- `print()` keeps no style.

## 5. Threat model

| Threat | Where | Answer |
| --- | --- | --- |
| A pattern or text from host output makes matching slow (ReDoS) | `re` | RE2: time linear in the text, no backtracking. The text is capped at 16 MiB and charged to the step budget |
| A course loops over big outputs to stall the run | `re`, `format.table` | The step budget counts the bytes scanned, and the run deadline still holds |
| Memory exhaustion through patterns or results | `re`, `yaml.encode`, `format.table` | Pattern 4096 bytes and RE2's program limit; cache 1024 patterns; YAML and table results 4 MiB; table 10,000 rows |
| A secret leaks by matching (an oracle through `if`) | `re` | Secrets are refused as pattern, text and `repl` |
| A secret leaks into a log through YAML or a table | `yaml.encode`, `format.table` | `yaml.encode` returns a Secret, rendered only into operations that take secrets. `format.table` refuses secrets |
| Host output or course text drives the terminal (escape sequences, OSC 8 links, title changes) | log styles, tables | Styles are names that `human` maps to its own sequences. Message text, tables included, stays filtered by `safe` |
| A value written into YAML changes the file's structure (a key injected through a string) | `yaml.encode` | The encoder quotes and escapes every string; no anchors or tags are written. The round-trip property is fuzzed |
| A run reads different results on a second run | all | No clock, randomness or environment. Map keys are sorted. The cache never changes a result |

## 6. Tests

- **`re`:**
  - table tests for each function: groups that do not take part, named groups, `n`, empty matches (`re.split("x*", "abc")`), anchors, inline flags, `$` and `${name}` in `repl`;
  - errors: a bad pattern, a pattern over 4096 bytes, a secret in each position;
  - Unknown in each position, in check mode;
  - the step charge: a search over 64 KiB costs 1024 steps, and a loop over a big text ends with `step budget exhausted`;
  - the cache: a run with 2000 patterns gives the same results as a run without a cache;
  - preflight: a literal bad pattern is a finding, and a computed one is not.
- **`yaml.encode`:**
  - table tests: the strings that need quotes, multiline strings, nested values, structs, sorted keys, `indent = 4`;
  - refused values: non-string keys, NaN, a host;
  - a secret gives a Secret that `file.content(secret_data =)` accepts and `data =` refuses;
  - an Unknown gives an Unknown.
- **`format.table`:**
  - alignment, `None` cells, wide and combining characters, rows of the wrong length, newlines and tabs in cells, the limits.
- **Log styles:**
  - the event's attribute;
  - `human` with colour on and off, and `NO_COLOR`;
  - the reserved name, and a bad style.
- **Fuzz targets (rule 9):**
  - `FuzzRe`: a pattern and a text from the fuzzer; it never panics, and its results agree with `regexp` used directly;
  - `FuzzYAMLEncode`: a value built from fuzz bytes; `yaml.decode(yaml.encode(v)) == v`, and the same `v` always gives the same text;
  - `FuzzTable`: cells from the fuzzer; no panic, and every line has the same display width when no cell is empty.
- **Benchmarks:** `re.search` over 1 MiB, cached and not cached; `yaml.encode` of a 1 MiB structure; `format.table` of 10,000 rows.

## 7. Documentation

- **Manual, language part:** sections for `re`, `yaml.encode`, `format.table` and log styles, with an example each:
  - parsing `ss -ltn` with `re.find_all`;
  - writing a Patroni YAML with `yaml.encode`;
  - a table of hosts and versions.
- **Core spec:** §3 Builtins (summary) gains `re`, `format` and `yaml.encode`, and `log.*` gains `style`.
- **Preflight spec:** the finding for a bad literal pattern.
- The backlog rows B-32, B-33 and B-34 point to this spec.

## 8. Out of scope

- **Coloured tables, and styles inside a message.** A style applies to the whole message.
- **Backreferences and lookaround.** RE2 has neither, and that is why it is linear.
- **`json.encode` with sorted keys or indentation.** `json.indent` exists. Starlark's `json.encode` already sorts dict keys.
- **YAML comments, anchors and multiple documents.**
