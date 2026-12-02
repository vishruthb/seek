# Invariants

This file lists the implicit invariants of seek, how each was checked, and the result. The first table covers the pure code; the second covers streaming, rendering and the interface.

Methods:

- **proof-by-construction**: an argument from the code structure. The argument is in the notes.
- **exhaustive-bounded**: every input in the stated finite domain was checked. This proves the invariant for that domain only (small-scope hypothesis).
- **fuzz-evidence**: Go native fuzzing. This is evidence, not proof. Run counts are in the fuzz table.
- **counterexample**: a concrete minimal input that violates the invariant.

Where a counterexample was fixed, the Result column says where. The same test re-checks the invariant after the fix.

File names without a directory are in `internal/app`. The other packages are under `internal/`.

Tests:

- New tests are in `invariants_test.go` in each package.
- Regression tests for counterexamples that were fixed later are in `regressions_test.go`.
- Exhaustive alphabets are written as lists of symbols, where one symbol can be several characters. Shortlex enumeration means the first failure reported is a minimal one.

## Results

| Invariant | Where | Method | Result | Test name |
|---|---|---|---|---|
| `len(out) <= limit` for limit >= 1 (limit <= 0 means "no limit" and returns the input) | extract.go `truncateMiddleBytes`, `truncateEndBytes`, `safeBytePrefix`, `safeByteSuffix` | proof-by-construction | holds | TestInvariantByteTruncationHelpers |
| Valid UTF-8 in gives valid UTF-8 out | same | counterexample | violated by `truncateMiddleBytes("é", 1)`; fixed in extract.go; 1,624,210 (string, limit) pairs pass after the fix | TestInvariantByteTruncationHelpers, TestInvariantTruncateMiddleBytesLimitOneRegression |
| Prefix helpers return a prefix and the suffix helper a suffix. `truncateMiddleBytes` returns `s[:i] + s[j:]` with `i <= limit/2` and `len(s)-j <= limit-limit/2` (a prefix when limit is 1). On valid input fewer than 4 bytes are given up. All four are idempotent | same | exhaustive-bounded | holds: 137,257 strings of <=6 symbols over {`a`, `é`, `日`, `😀`, 0xff, 0x80, ESC}, limits 1..len+1 | TestInvariantByteTruncationHelpers |
| `fullOutput` <= 16 KB, `errorContext` <= 4 KB, `searchQuery` <= 100 bytes | extract.go `ExtractError` | proof-by-construction | holds | TestInvariantExtractErrorBounds |
| All three outputs are valid UTF-8 with no ESC, DEL, C1 or C0 other than `\n` `\t`. `searchQuery` is one line. `fullOutput` is a fixpoint of `ExtractError` | extract.go `ExtractError` | exhaustive-bounded | holds: 11,111 strings of <=4 symbols over {`x`, ESC, `[`, BEL, CR, LF, U+009B, 0xff, NUL, `error: `}, plus 9 larger inputs (0.4 to 93 KB) built around the truncation seams and byte limits | TestInvariantExtractErrorBounds |
| `normalizeSearchText` is idempotent and removes ``:()[],;"'` `` | extract.go | proof-by-construction | holds; exhaustive check of 111,111 strings agrees | TestInvariantNormalizeSearchTextIdempotent |
| `sanitizeTerminalText` output has no ESC, CR, DEL, C1 or C0 other than `\n` `\t`, is valid UTF-8, and is idempotent | safety.go | proof-by-construction | holds; exhaustive check of 177,156 strings agrees | TestInvariantSanitizeTerminalText |
| `sanitizeInlineText` output has no newline or other Unicode space except single inner spaces, and is idempotent. `sanitizeURLText` has no controls and is idempotent | safety.go | proof-by-construction | holds | TestInvariantSanitizeTerminalText |
| `validateExternalURL` result reparses as an absolute http/https URL with a host, no userinfo and no control characters | safety.go | exhaustive-bounded | holds: 113,105 URLs (5 scheme prefixes x bodies of <=4 symbols over {`a @ : / % # ? [ ]`, space, ESC, `\`}), 5,632 accepted | TestInvariantValidateExternalURL |
| `validateExternalURL` is a fixpoint: `v(v(x)) == v(x)` | safety.go | counterexample | violated by `http://a? #`; fixed in safety.go; the exhaustive domain passes after the fix | TestInvariantValidateExternalURL |
| `String()` is the same for every chunking of the same byte stream | pipe.go `middleTruncatingBuffer` | proof-by-construction | holds | TestInvariantMiddleTruncatingBufferChunking |
| `len(String()) <= 16 KB`, and `String() == stream` whenever the stream is <= 16 KB (not only <= 8 KB) | pipe.go | proof-by-construction | holds | TestInvariantMiddleTruncatingBufferChunking |
| For a valid UTF-8 stream, `String()` is valid UTF-8 and equals `truncateMiddleBytes(stream, 16 KB)` | pipe.go | counterexample | violated at both seams; fixed in pipe.go; after the fix 318 streams pass, with 41,831 chunkings. The 9 random-byte streams are checked only for the length bound and chunking invariance, because these UTF-8 checks apply to valid streams. Chunkings checked: (all 2-chunk splits of one 19 KB stream, splits within 16 bytes of each seam, random and byte-at-a-time chunkings) | TestInvariantMiddleTruncatingBufferChunking, TestInvariantMiddleTruncatingBufferSeamRegression |
| No data race when stdout and stderr share one buffer | pipe.go `captureCommandOutput` | proof-by-construction | holds | (none) |
| A path that is returned is canonical and inside the resolved base dir, and it is accepted exactly when its symlink-resolved target is inside | attachments.go `resolveAttachmentPath` | exhaustive-bounded | holds: on one fixture, every relative path of <=4 tokens over 12 path tokens (including `..`, `.`, symlinks to outside, to the parent, to base itself, loops, a dangling link, `..foo.txt`). Also every path of <=3 tokens under 4 absolute prefixes, and under an unresolved symlinked base. 32,044 calls, 1,178 accepted, 0 escapes. A symlinked base passed unresolved accepts nothing | TestInvariantResolveAttachmentPathStaysInsideBase |
| `Start+2 <= cursor <= End <= len(runes)`, the prefix is right, the new cursor is in `[0, len(runes(next))]`, text outside `[Start,End)` is kept, and `@[value]` is inserted at the cursor. All indices are rune indices | attachments.go `activeAttachmentCompletion`, `insertAttachmentValue` | exhaustive-bounded | holds: 55,987 strings of <=6 symbols over {`@ [ ] a 日 😀`}, cursors -1..n+1 (492,687 pairs), 2 suggestions | TestInvariantAttachmentCompletionInsert |
| The completion range never swallows a later `@[` token | attachments.go `activeAttachmentCompletion` | counterexample | violated by `@[@[]` with cursor 2; fixed in attachments.go | TestInvariantAttachmentCompletionInsert, TestInvariantAttachmentCompletionKeepsLaterToken |
| The inserted token parses back to the suggestion | attachments.go | counterexample | violated by a file named `a]b.txt`; fixed: names containing `]` are no longer offered, since `@[...]` cannot express them | TestCounterexampleAttachmentSuggestionWithBracket |
| A valid UTF-8 file over 24 KB is accepted and cut on a rune boundary | attachments.go `loadAttachedFile` | counterexample | violated whenever the 24 KB cut lands inside a rune; fixed in attachments.go | TestInvariantLoadAttachedFileTruncatesOnRuneBoundary |
| Total attachment bytes <= 96 KB, and one file counts once however it is spelled | attachments.go | proof-by-construction | holds | TestInvariantAttachmentTotalBytesBounded |
| `newerReleaseAvailable` is a strict weak order (irreflexive, asymmetric, transitive, with transitive incomparability). It agrees with lexicographic (major, minor, patch) and treats unparsable strings as a bottom class | update.go | exhaustive-bounded | holds: 391 strings (every version with major, minor and patch in 0..3, each with or without `v` and with suffix none, `-rc1` or `+build.7`, plus 7 others), 152,881 pairs, 59,776,471 triples | TestInvariantNewerReleaseAvailableStrictWeakOrder |
| `split(join(tokens, sep)) == tokens` for tokens without quotes, backslash or whitespace | clipboard.go `splitCommandLine` | exhaustive-bounded | holds: 75,895 lists of <=3 tokens of 1 or 2 symbols over {`a - 日 = / 😀`}, x 4 separators | TestInvariantSplitCommandLineRoundTrip |
| Quoting a non-empty token with no quote char and no backslash keeps it | clipboard.go | exhaustive-bounded | holds: 18,660 tokens of <=5 symbols over {`a`, space, tab, `'`, `"`, `日`, `-`} | TestInvariantSplitCommandLineQuotedToken |
| Unterminated quote is an error, and only then (no backslash) | clipboard.go | exhaustive-bounded | holds: 87,381 strings of <=8 symbols over {`a`, space, `'`, `"`} | TestInvariantSplitCommandLineUnterminatedQuote |
| Quoting keeps backslashes | clipboard.go | counterexample | violated by `'a\b'`; fixed in clipboard.go with POSIX rules (single quotes literal, inside double quotes a backslash escapes only `"` and `\`) | TestCounterexampleSplitCommandLineBackslashInQuotes |
| Quoting keeps the empty token | clipboard.go | counterexample | violated by `prog ""`; fixed in clipboard.go | TestCounterexampleSplitCommandLineEmptyQuotedArg |
| `Search` never returns an error for any query string | history/history.go `buildFTSQuery`, `Search` | counterexample | violated by `"` (and `*`, `-`, `:`, `(`, `^`, `+`, `{`, NUL); fixed in history/history.go; after the fix 4,369 queries pass on a real FTS5 store, and a bare CJK query still finds its record | TestInvariantSearchNeverErrors |
| `buildFTSQuery` returns either prefix terms joined by AND or one quoted FTS5 string with no NUL | history/history.go | exhaustive-bounded | holds after the fix: 4,369 queries of <=3 symbols over {`a " * - : ( ^ +`, space, `é 日`, NUL, `_ AND NEAR '`} | TestInvariantSearchNeverErrors |
| `Thread(id)` is ordered root to leaf, the root has no parent, and each `ParentID` is the previous `ID`. Any parent cycle gives an error | history/history.go | exhaustive-bounded | holds: all 625 parent functions on 4 records (self loops and every cycle shape included), 2,500 Thread calls | TestInvariantThreadParentChains |
| `Thread` terminates | history/history.go | proof-by-construction | holds | TestInvariantThreadDepthLimit |
| `Save` then `Get` round-trips every field (`CreatedAt` as the same instant, returned in UTC) | history/history.go | counterexample | violated: a `CreatedAt` outside years 0 to 9999 in UTC saves but cannot be read, and then `Recent` fails for the whole store; fixed in history/history.go (`Save` rejects it); after the fix, of 330 listed records 240 round-trip and the 90 with out-of-range years are rejected by `Save` | TestInvariantSaveGetRoundTrip |
| `normalizeDepName` is idempotent | context/detectors.go | counterexample | violated by `a "`; fixed in context/detectors.go; after the fix the exhaustive check passes (299,593 strings of <=6 symbols over {`a A`, space, `" '`, tab, `É -`}) and so does the all-code-point lemma | TestInvariantNormalizeDepNameIdempotent, TestInvariantToLowerIdempotentAllRunes |
| `uniqueNonEmpty` never panics, and returns the first occurrences, capped at limit when limit > 0 | context/detectors.go | counterexample | violated: any limit < 0 panics; fixed in context/detectors.go; after the fix 1,555 lists x limits -2..5 pass | TestInvariantUniqueNonEmpty |
| `DetectContext` terminates | context/context.go | proof-by-construction | holds | (none) |
| `normalize` is idempotent, and `normalize(DefaultConfig()) == DefaultConfig()` except `HistoryDBPath` | config.go (report only) | proof-by-construction | holds; exhaustive check of 23,040 configs agrees | TestInvariantConfigNormalizeIdempotent |
| `writeConfigFile` + `loadConfigFile` round-trips every field, including history, provider, model, base_url, `[keys]` and the legacy keys | config.go | exhaustive-bounded | holds after the fixes below: single-field configs over 11 string fields, values of <=2 symbols over {`a " \ é 😀`, space, LF, tab, `# '`, NBSP} | TestInvariantConfigRoundTrip |
| Round trip keeps `history_enabled` and `history_db_path` | setup.go `renderConfigTOML` (report only) | counterexample | violated: `history_enabled = false` came back true; fixed in config.go, which now writes both keys. A second loss found while adapting the test: legacy `openai_*`/`ollama_*` values were dropped on rewrite; also fixed | TestCounterexampleConfigRoundTripHistoryFields |
| Round trip of any value that writes successfully | setup.go `renderConfigTOML` (report only) | counterexample | violated by `browser = "\x01"`; fixed: values are written as TOML basic strings (`\uXXXX` for controls) and invalid UTF-8 is rejected at write time | TestCounterexampleConfigRoundTripControlCharacters |
| `/toggle` and `/mode` do not write env-only secrets to disk | commands.go, config.go | counterexample | violated; fixed: config writes re-read the file and change one field (`updateConfigFile`) | TestCounterexampleToggleThemePersistsEnvSecrets, TestCounterexampleModeCommandPersistsEnvSecrets, TestUpdateConfigFileKeepsFileValuesAndSkipsEnvSecrets |
| The chat endpoint URL is the provider's endpoint | llm/client.go `endpointURL` | counterexample | violated for bases whose version segment is not last (Gemini `/v1beta/openai`, DeepInfra `/v1/openai`); fixed: a version segment anywhere in the path is kept | TestEndpointURLHandlesVersionSegments, TestInvariantChatCompletionsURLKnownBases |
| `validateBaseURL` accepts plain http only for hosts on this machine or a private network: localhost, `*.local`, single-label names, and loopback, private, link-local, CGNAT or unspecified IPs | llm/http_client.go | proof-by-construction | holds; widened on purpose so compose services, Tailscale and `OLLAMA_HOST=0.0.0.0` work | TestInvariantValidateBaseURLLocalHTTP |
| `lipgloss.Width(out) <= w` and valid UTF-8, for w in 0..12 | app.go `truncateForHeader`, input_suggestions.go `truncateSuggestionLine`, ui `truncate`, ui `truncateWidth` | counterexample | violated by `日` at w=1 (and `☺` U+FE0F `a` at w=2 for `truncateWidth`); fixed by deleting all four and using one grapheme-aware `ui.Truncate` (x/ansi) | TestInvariantTruncateWidthFits |
| `ui.Truncate` fits w and `ui.PadRight` gives exactly w cells, including variation selectors, ZWJ sequences and flags | ui/theme.go | exhaustive-bounded | holds: strings of <=4 symbols over {`a`, `é`, `e`+U+0301, `日`, `😀`, `☺`+U+FE0F, `👨`+ZWJ+`👩`, a flag}, w in 0..12 | TestInvariantTruncateWidthFits |
| `parseSlashInput` agrees with the `strings.Fields` split that `runSlashCommand` uses | commands.go | counterexample | violated on 1,736 of 19,608 inputs, minimal `//` U+00A0; fixed by deriving it from `strings.Fields`; all 19,608 pass | TestCounterexampleParseSlashInputMatchesFields |

Width-check domain: 2,801 strings of <=4 symbols over {`a`, `é`, `e`+U+0301, `日`, `😀`, `☺`+U+FE0F, `👨`+ZWJ+`👩`}, times w in 0..12, which is 36,413 pairs. The check covers valid UTF-8 input only: `lipgloss.Width("\xff")` is 0.

## Fuzz runs

Each target ran for 25 s with `go test -run '^$' -fuzz '^Name$' -fuzztime 25s`. The default suite runs only the seed corpus. Every row in this table is fuzz-evidence. No run found a failing input.

| Target | Invariant checked | Execs | Result |
|---|---|---|---|
| FuzzByteTruncationHelpers | all byte-helper properties above, any string and limit | 636,881 | pass |
| FuzzNormalizeSearchText | idempotent, special characters removed | 233,316 | pass |
| FuzzSanitizeTerminalText | terminal, inline and URL sanitizer properties | 74,843 | pass |
| FuzzValidateExternalURL | result properties and fixpoint (after the fix) | 209,080 | pass |
| FuzzExtractError | length bounds, UTF-8, no controls, fixpoint | 269,283 | pass |
| FuzzMiddleTruncatingBuffer | matches `truncateMiddleBytes` on valid streams, length bound, chunk-size invariance (streams of about 8 to 17 KB) | 251,571 | pass |
| FuzzAttachmentCompletion | completion and insert properties, any cursor | 379,764 | pass |
| FuzzSplitCommandLine | equals a whitespace split when there are no quotes or backslashes | 251,885 | pass |
| FuzzSearchNeverErrors (history) | `Search` never errors; query shape | 67,394 | pass |
| FuzzSaveGetRoundTrip (history) | `Save` then `Get` round trip, any strings, times and zones | 65,481 | pass |

## Proof notes

**Byte truncation helpers.**
- Length: `safeBytePrefix` returns `text[:k]`, and `k` only decreases from `limit`. `safeByteSuffix` returns `text[start:]`, and `start` only increases from `len-limit`. `truncateMiddleBytes` concatenates a prefix of at most `limit/2` bytes and a suffix of at most `limit-limit/2` bytes. The two pieces cannot overlap, because that branch runs only when `len(text) > limit`.
- Idempotence: every output is at most `limit` bytes long, so a second call takes the `len(text) <= limit` early return.
- UTF-8: for valid UTF-8, `isRuneBoundary` is exactly "not a continuation byte", so both loops stop on a rune start.

**ExtractError bounds.** Every non-empty return passes `fullOutput` through `truncateMiddleBytes(_, 16384)`, `errorContext` through `truncateEndBytes(_, 4096)`, and `searchQuery` through `truncateEndBytes(_, 100)`. The other returns are `""`.

**normalizeSearchText.**
- After one call there are no backticks and none of the replaced characters, so the regex and the replacer do nothing the second time.
- `TrimSpace` removes all leading and trailing Unicode space, so the final `\s+` collapse cannot create any.
- Every inner ASCII whitespace run is already a single space, so the collapse does nothing the second time.

**sanitizeTerminalText.**
- The final loop writes only `\n` (also for `\r`), `\t`, and runes that are >= U+0020 and outside U+007F..U+009F. ESC is U+001B, so it never survives.
- `range` decodes invalid bytes as U+FFFD, and `WriteRune` encodes it validly, so the output is valid UTF-8.
- The output contains no ESC, so the escape regex is a no-op on it, and every rune in it passes the loop unchanged. So the function is idempotent.

**sanitizeInlineText and sanitizeURLText.**
- `strings.Fields` splits on `unicode.IsSpace`, which includes `\n`, `\r`, U+0085, U+2028 and U+2029. Joining with `" "` therefore leaves only single inner spaces.
- `sanitizeURLText` uses the same rune filter without the newline exceptions, then `TrimSpace`. A second pass therefore changes nothing.

**middleTruncatingBuffer.** By induction on `Write` calls, after a total of `T` bytes:
- `head == stream[:min(T, 8192)]`;
- `tail` holds the last `min(T-8192, 8192)` bytes of `stream[8192:T]`, and is empty when `T <= 8192`;
- `truncated == (T > 8192)`.

A write fills `head` from the front of `p` in stream order. It then appends the rest of `p` to `tail` and keeps the last 8192 bytes. The last 8192 bytes of (old tail + rest) are the last 8192 bytes of `stream[8192:T']`, because anything cut earlier came before them. So `String()` depends only on the stream, not on how it was chunked.

`tail` is trimmed only when it exceeds 8192 bytes, which means `T > 16384`. So any stream up to 16 KB is returned unchanged. The fix trims only when `T > 16384`. In that case `head` ends at stream byte 8192 and `tail` starts at `T-8192`, the same cut points that `truncateMiddleBytes` uses. On valid UTF-8:
- "the last rune of `head` is incomplete" is the same condition as "stream byte 8192 is a continuation byte";
- dropping leading continuation bytes from `tail` is what `safeByteSuffix` does.

**Shared stdout and stderr buffer.** `captureCommandOutput` sets `cmd.Stdout` and `cmd.Stderr` to the same `*middleTruncatingBuffer`. In that case os/exec documents that at most one goroutine calls `Write` at a time.

**resolveAttachmentPath.**
- The returned path is the output of `filepath.EvalSymlinks`, so it has no symlink components.
- It is returned only when `filepath.Rel(baseDir, path)` does not start with `..`, which means it is lexically under `baseDir`.
- Every prefix of a canonical path is itself canonical. So when the path is lexically under `baseDir`, it is under the real directory `baseDir` names.
- `prepareAttachedFiles` always passes the base through `attachmentBaseDir`, which resolves symlinks.

Not covered: a race where a path component is swapped for a symlink between this check and `os.Open` in `loadAttachedFile`. That is a time-of-check to time-of-use window for a local attacker who can write to the project directory.

**Total attachment bytes.**
- `loadAttachedFile` checks `total + len(data) > 96 KB` before adding.
- `data` is at most 24 KB, and `Content` is a trimmed copy of `data`.
- `prepareAttachedFiles` skips a canonical path it has already seen, so one file counts once however it is spelled.

**Thread termination.**
- The loop runs at most 200 times.
- Before each `Get` it checks a `seen` set, so a cycle is reported as soon as an id repeats.
- Records are collected from leaf to root and then reversed. Each record after the first is `Get(*prev.ParentID)`, so `rec[k+1].ParentID == rec[k].ID` after the reversal.

**normalizeDepName after the fix.** It is `TrimFunc(ToLower(x), isSpaceOrQuote)`. `TestInvariantToLowerIdempotentAllRunes` checks every code point: `unicode.ToLower` is idempotent and never changes whether a rune is a space or quote. So `ToLower` is a no-op on the output, and the output's first and last runes are not trimmed.

**DetectContext termination.** The loop runs at most `maxWalkDepth+1` (11) times. It also stops when `filepath.Dir` reaches a fixed point.

**config normalize.**
- Every enumerated field is mapped to a canonical value, and a canonical value maps to itself.
- `MaxResults` and `MaxTurns` become positive and stay positive.
- URL, model and `HistoryDBPath` are replaced only when blank, and the replacements are not blank.
- `DefaultConfig()` already holds the canonical values.

**chatCompletionsURL.** It trims trailing slashes. It then appends `/chat/completions` if the base ends in `/v1`, and `/v1/chat/completions` otherwise.

**validateBaseURL.** With `requireTLSForRemote`, a non-https URL is rejected unless `isLocalEndpointHost(host)` holds. That is true only for `localhost`, names ending in `.local`, and IPs that are loopback, private (RFC 1918, fc00::/7) or link-local unicast.

## Counterexample notes

Each note gives the minimal input, what was observed, what was expected, and the status.

1. **truncateMiddleBytes, limit 1** (extract.go)
   - Input: `truncateMiddleBytes("é", 1)`.
   - Observed: `"\xc3"`. Expected: valid UTF-8.
   - Fixed in extract.go: the `limit < 2` branch uses `safeBytePrefix` and now returns `""`. No caller passes limit 1 today.

2. **validateExternalURL fixpoint** (safety.go)
   - Input: `http://a? #`.
   - Observed: the first call returns `http://a? ` (the empty fragment is dropped, which exposes the space in the query). The second call trims it to `http://a?`.
   - Expected: `v(v(x)) == v(x)`.
   - Fixed in safety.go: the result is trimmed.

3. **middleTruncatingBuffer seams** (pipe.go)
   - Inputs: the 16,385-byte stream `"a"x8191 + "é" + "b"x8192` (head side), and the 16,386-byte stream `"a"x8192 + "xé" + "b"x8191` (tail side).
   - Observed: `String()` keeps the lone `\xc3` before the cut, or starts with a lone `\xa9`.
   - Expected: valid UTF-8, equal to `truncateMiddleBytes(stream, 16384)`.
   - Fixed in pipe.go: `String()` drops the partial rune on each side, only when the middle was dropped.
   - Impact before the fix was small: `ExtractError` runs `strings.ToValidUTF8` on the text, which removed the bytes.

4. **Attachment completion swallows the next token** (attachments.go)
   - Minimal input: `@[@[]`, cursor 2. Observed: `End` is 5, so inserting `x` gives `@[x] ` and deletes `@[]`.
   - Readable input: `@[ma explain @[b.go]`, cursor 4. Inserting `main.go` gave `@[main.go] ` and lost ` explain @[b.go]`.
   - Expected: `@[main.go] explain @[b.go]`.
   - Fixed in attachments.go: the forward scan for `]` stops at the next `@[`.

5. **Attachment name containing `]`** (fixed; see the table)
   - Input: the project has a file `a]b.txt`, and `listLocalFiles` offers it.
   - Observed: inserting it gives `@[a]b.txt] `. `prepareAttachedFiles` then parses the token as `a` and fails with `lstat .../a: no such file or directory`.
   - Expected: `a]b.txt` is attached.
   - A fix needs an escape in the `@[...]` grammar. The test asserts that the offered name can be attached, so leaving such names out of the suggestions would not satisfy it.

6. **Attachment cut inside a rune** (attachments.go)
   - Input: a file of `"a"x24575 + "é" + "tail"`.
   - Observed: `attachment "f.txt" is not a UTF-8 text file`. All six cut positions inside 2-, 3- and 4-byte runes failed.
   - Expected: the file is attached, truncated to 24,575 bytes.
   - Fixed in attachments.go: the cut backs off at most 3 bytes to a rune start. A file of only continuation bytes is still rejected.

7. **splitCommandLine backslash** (fixed; see the table)
   - Input: `'a\b'`. Observed: `["ab"]`. Expected (POSIX single quotes): `["a\b"]`.
   - A Windows path such as `"C:\Program Files\Chrome\chrome.exe" --new-window` becomes `C:Program FilesChromechrome.exe`. This affects the `browser` setting on Windows.
   - Unquoted backslashes are escapes by design, so this needs a decision on the quoting rules.

8. **splitCommandLine empty argument** (fixed; see the table)
   - Input: `prog ""`. Observed: `["prog"]`. Expected: `["prog", ""]`.
   - Low impact for a browser command.

9. **History search syntax errors** (history/history.go)
   - Input: `Search("\"", 5)`.
   - Observed: `SQL logic error: unterminated string`. `*` gave `unknown special query`. `-`, `:`, `(`, `^`, `+`, `{` and NUL gave `fts5: syntax error`.
   - Expected: no error.
   - Cause: when a query has no ASCII word characters, `buildFTSQuery` passed the raw text to MATCH. A quoted NUL also fails, so stripping NUL is needed as well as quoting.
   - Fixed in history/history.go: this case now becomes one FTS5 string, with `"` doubled and NUL removed. `Search("日本語")` still returns the record it returned before.

10. **History timestamps outside four-digit years** (history/history.go)
    - Input: `Save` with `CreatedAt = 9999-12-31T23:00:00-05:00`, which is year 10000 in UTC. Years 10000 and -1 fail the same way.
    - Observed: `Save` succeeds. `Get` fails with `unsupported time format "10000-01-01T04:00:00Z"`, and `Recent` then fails for every caller.
    - Expected: the round trip works, or `Save` rejects the record.
    - Fixed in history/history.go: `Save` returns an error for such a time.
    - Round-trip notes: `CreatedAt` comes back as the same instant in UTC, so compare with `Equal`, not `==`. A zero `CreatedAt` takes the database default `CURRENT_TIMESTAMP`, at whole-second precision.

11. **normalizeDepName** (context/detectors.go)
    - Input: `a "`. Observed: `a ` the first time and `a` the second time. Expected: idempotent.
    - Fixed in context/detectors.go: spaces and quotes are trimmed in one `TrimFunc`.

12. **uniqueNonEmpty negative limit** (context/detectors.go)
    - Input: `uniqueNonEmpty(nil, -2)`. Observed: `panic: makeslice: cap out of range`. Expected: no panic; limit <= 0 means no limit, as the loop already treats it.
    - Fixed in context/detectors.go: the capacity is clamped at 0. The only caller passes 15, so this was latent.

13. **Config loses history settings** (fixed; see the table)
    - Input: `writeConfigFile` with `HistoryEnabled=false` and `HistoryDBPath="/custom/history.db"`, then `loadConfigFile`.
    - Observed: `history_enabled=true`, and the path is reset to `~/.config/seek/history.db`. Expected: false, and the custom path.
    - `renderConfigTOML` writes neither key. The setup wizard, `/toggle` and `/mode` all call `writeConfigFile`. So a user who turned history off by editing the file has it silently turned back on.

14. **Config escapes are not TOML** (fixed; see the table)
    - Input: `Browser = "\x01"`.
    - Observed: the file contains `browser = "\x01"`, and `loadConfigFile` fails with `invalid escape in string '\x'`. `LoadConfig` at startup fails the same way.
    - The same happens for DEL, BEL (`\a`), VT (`\v`), ESC and invalid UTF-8 (`\xff`).
    - Expected: what is written loads back, or the write is refused.
    - Fix direction: encode with the TOML library, or emit `\uXXXX`.

15. **Env secrets written to disk** (fixed; see the table)
    - Input: `TAVILY_API_KEY` and `OPENAI_API_KEY` set only in the environment, and a config file without keys. Then `/toggle` or `/mode learning`.
    - Observed: `config.toml` now contains both keys in plain text. Expected: env-only values stay out of the file.
    - Cause: `m.config` comes from `LoadConfig`, which has already merged `applyEnvOverrides`. `toggleThemePreference` and `applySessionConfigAndSave` write that config back.
    - By the same code path, other env and flag overrides would be persisted too (`OLLAMA_HOST`, `OPENAI_BASE_URL`, `SEEK_FORMAT`, `SEEK_THEME`, `--backend`, `--model`). That follows from the code; only the two keys were tested.

16. **chatCompletionsURL with a non-final version segment** (fixed; see the table)
    - Input `https://generativelanguage.googleapis.com/v1beta/openai`:
      - observed `.../v1beta/openai/v1/chat/completions`;
      - expected `.../v1beta/openai/chat/completions`.
    - Input `https://api.deepinfra.com/v1/openai`:
      - observed `.../v1/openai/v1/chat/completions`;
      - expected `.../v1/openai/chat/completions`.
    - The expected URLs are taken from the providers' OpenAI-compatible documentation and were not checked against the live services from here.
    - The default Groq base, OpenRouter, Together and OpenAI are built correctly.

17. **Width truncation** (fixed; see the table)
    - `truncateForHeader` and `ui.truncate`:
      - Minimal input: `日`, w=1 gives `日`, 2 cells.
      - For w > 3 they keep `w-3` runes plus `...`, so `日本語日本` at w=5 gives `日本...`, 7 cells.
    - `truncateSuggestionLine`:
      - Minimal input: `日`, w=1 gives `"\xe6"`, invalid UTF-8, because it byte-slices at width 1.
      - At other widths it keeps `w-1` runes plus `…`.
    - `ui.truncateWidth`:
      - Minimal input: `☺` U+FE0F `a`, w=2 gives `☺️…`, 3 cells.
      - Cause: it sums per-rune widths (1 + 0), but the grapheme is 2 cells wide.
      - It holds on the tested alphabet without variation selectors.
    - Fix direction: walk graphemes with the same width function that `lipgloss.Width` uses.

18. **parseSlashInput and strings.Fields** (fixed; see the table)
    - Minimal input: `//` U+00A0. Observed: command `/` and argument U+00A0, while `strings.Fields` gives `["/"]`.
    - Readable inputs:
      - `/ mode` gives command `mode` and argument `mode`.
      - `/mode a<TAB>b` gives argument `a<TAB>b` with an argument slot, although there are three fields.
    - Cause: the code trims only ASCII space and tab, `TrimPrefix(withoutSlash, fields[0])` fails when a space follows the slash, and the "argument complete" test looks only for ASCII space.
    - Impact is limited to the suggestion list, because `executeSlashCommand` uses `strings.Fields`.

## Interface, streaming and rendering

| Invariant | Where | Method | Result | Test name |
|---|---|---|---|---|
| Streaming then finishing prints exactly what printing the finished answer once would: no block is printed that the final answer changes or strips | transcript.go `answerBlocks`, `collectInline` | proof-by-construction plus exhaustive-bounded | proof: `splitMarkdownBlocks` scans left to right and closes block i only on the first character of an unindented line after blank lines outside a fence, so in any prefix every block but the last is final; a block opening a sources section is held back until the end. Checked at every byte cut of a corpus answer with lists, an indented continuation, a fence with a blank line and a `**Sources:**` tail. Found a counterexample on the way: `**Sources:**` (colon inside the bold) was never stripped by `sanitizeAssistantResponse`; fixed in the regex | TestInlineStreamingPrintsOnlyFinalBlocks, TestSanitizeAssistantResponse |
| Every rendered markdown line is at most the width (for width >= 2, the widest grapheme), has no trailing whitespace, and keeps the source words in order | ui/markdown.go | exhaustive-bounded plus fuzz-evidence | holds: 11 corpus documents (tables, CJK, emoji, ZWJ, links, nested lists, fences) at every width 2..60, plus 3,000 random documents over 23 markdown tokens | TestRenderMarkdownLinesFitWidth, TestRenderMarkdownRandomInputsFitWidth, TestRenderMarkdownKeepsWordsInOrder |
| Only http(s) links become OSC 8 hyperlinks, and link targets contain no control characters | ui/markdown.go `safeHyperlink`, transcript.go `sourceRow` | proof-by-construction | holds | TestRenderMarkdownStylesAndLinks |
| A stream batch never drops its terminal event (done or error) and never merges events past it | session.go `waitForStream` | proof-by-construction | holds: the drain loop stops at the first terminal event | TestStreamBatchCarriesTerminalEvent |
| `phase` is a single enum, so "searching", "reading" and "writing" can never hold together; the old three booleans could | model.go | proof-by-construction | holds by type | (none) |
| Every view fits the terminal (lines <= width, line count <= height) in both modes, at 42x16, 80x24 and 120x40, while idle, typing a command, streaming, done and with sources focused | view.go | exhaustive-bounded | holds for those 30 states | TestViewsFitTerminal |
| An older flash timer never clears a newer message | model.go `flashFor` | counterexample | violated before: any `flashClearMsg` cleared the current message; fixed with a sequence number | TestOlderFlashTimerDoesNotClearNewerFlash |
| A history save that finishes after `/new` or `/resume` never lands on the new chat | session.go, model.go | counterexample | violated before (saves were keyed by turn index only); fixed with a chat generation number | TestStaleHistorySaveIsIgnoredAfterNewChat |
| A history save that finishes after a chat switch lands on the chat it was asked in, open or kept aside, and a save from before `/clear-history` lands nowhere | model.go `historySavedMsg`, threads.go | counterexample | the old rule (drop any save not for the open chat) breaks once chats are kept aside: the kept chat's next turn would lose its parent. Saves now find their chat by id, and clears use a separate history epoch | TestLateSaveReachesTheKeptChat, TestStaleHistorySaveIsIgnoredAfterNewChat |
| An answer streams into the chat it was asked in: no chat switch happens while a request is in flight | threads.go `switchBlocked` | exhaustive-bounded over the five switch paths (`/new`, `/side`, `/back`, the chat list, `/resume`) | holds | TestChatSwitchesWaitWhileAnswering |
| A side chat's first saved turn continues the turn it branched from, even when that turn's own save finishes after the branch | threads.go `branchHistoryID` | counterexample-driven test | holds; both branches stay resumable | TestSideChatSavesAsABranchOfItsParent |
| In full screen, typed keys reach the input after asking, an answer, an error, an overlay, a picker, a mode switch and a queued question that starts while the source list is open | keys.go, commands.go | exhaustive-bounded over those paths | violated before: answers moved focus to the reader, so the next question needed f or enter first; fixed | TestFullscreenInputKeepsFocusThroughATurn, TestFullscreenInputKeepsFocusAfterErrorsOverlaysAndPickers, TestQueuedQuestionInFullScreenKeepsTypingInTheInput |
| Recall never sends the open chat's own saved turns (they are already in the conversation), and sends nothing when recall is off or for piped input | memory.go `recallRelated`, session.go `startSearch` | exhaustive-bounded on a seeded store | holds | TestRecallSkipsTheOpenChatAndCanBeTurnedOff, TestRecallSendsMatchingEarlierChats |
| Recalled answers and notes are free of terminal control characters and capped (700 runes per recalled answer, 300 per note, 30 notes) | memory.go | proof-by-construction | holds: both pass through the terminal sanitizers and a rune cap | TestNotesRejectControlCharactersAndCap |
| A failed turn in the middle of a chat does not cut the saved thread | session.go `saveTurnToHistoryCmd` | counterexample | violated before: the next turn was saved without a parent, so `--resume` lost earlier turns; fixed by linking to the closest saved turn | TestFollowUpAfterFailedTurnStillLinksThread |
| A provider key is only sent to the provider it belongs to | config.go `resolveModel`, `applyEnvOverrides`, `[keys]` | counterexample | violated twice before release, both fixed: `SEEK_PROVIDER=groq` kept the file's `base_url`, so the Groq key went to that host; and the `custom` endpoint fell back to `OPENAI_API_KEY`. Now an env provider starts without the file's model and base_url, and `custom` only reads `SEEK_API_KEY` or its own `[keys]` entry. An explicit `base_url` set next to a hosted provider in the config still overrides it, by design | TestResolveModelOrder, TestEnvProviderDoesNotReuseFileEndpoint, TestCustomEndpointIgnoresOpenAIKey |
| `--last-error` only runs a command file you own that others cannot write | pipe.go, fileowner_unix.go | counterexample | violated before: any user who could create the file in a shared temp dir chose the command; fixed | TestLastErrorRefusesUntrustedCommandFile |
| Streaming render cost per token stays under 1 ms at 3 KB and 12 KB, inline and full screen | session.go, transcript.go, view.go | measurement (render CPU only; wall-clock is still search plus model time) | Like for like, at the tail of a 12 KB answer with a render after every token: 153 ms before, 203 µs (full screen) and 270 µs (inline) after. Whole-stream averages after: 31 µs (full screen) and 94 µs (inline) at 8 tokens per 33 ms frame, 126 to 178 µs in the worst case of one token per frame | TestStreamingRenderBudget |

## Other observations (not violations)

- **Pre-release suffixes.** `newerReleaseAvailable` ignores pre-release and build suffixes, so `v1.2.3-rc1` is never offered `v1.2.3`. That differs from SemVer 2.0 precedence, but `update_test.go` pins it on purpose for `-dev`.
- **Unparsable current version.** An unparsable current version always reports an update, so a build with a non-semver version string always sees an update notice and `seek update` reinstalls. The default `version` in internal/app/run.go is `v2.1.0`, so default builds are not affected.
- **validateBaseURL hosts.** Single-label hosts (`http://ollama:11434`), 100.64.0.0/10 (Tailscale) and `0.0.0.0` used to be rejected; they are now accepted as local. A scheme-less private host such as `192.168.1.5:11434` now gets `http://`, the way `OLLAMA_HOST` is usually written.
- **Thread depth.** `Thread` refuses chains longer than 200 records with "history thread is too deep".
- **Bidi and zero-width characters.** `sanitizeTerminalText` does not remove bidi controls (U+202E) or zero-width characters. That is outside the stated invariant.
- **Spaces in URL queries.** `validateExternalURL` can return a URL with a raw space inside the query (`http://a?b c`). It is passed as one argv element, not through a shell.
