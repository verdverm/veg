`fs_glob` finds environment/workdir paths matching Dagger directory glob expressions.

Input is `{ "requests": [{ "glob": string }] }`. Patterns run in order. Examples: `*/*.md`, `*/path/*.md`, `src/**/*.go`, `**/file.txt`, and `**/name.*`.

Output is `{ "results": [{ "index": integer, "glob": string, "output": string, "status": string, "error"?: string }] }`. `output` contains one matched path per line. Results are limited to 42 paths; a final `... results truncated` line indicates additional matches. Each result corresponds to the request at the same index and reports its own error. Globbing never advances the environment version.
