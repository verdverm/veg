`fs_grep` searches file content in the current session environment using a regular expression or literal string. Rust regex syntax is used; escape literal `.`, `[`, `]`, `{`, `}`, and `|` with backslashes.

Input is `{ "requests": [{ "path": string, "glob": string, "regexp": string }] }`. `path` selects the base file or directory, `glob` filters searched files, and `regexp` is the search expression. All three arguments are passed to the Dagger search operation. Requests run in order and results are limited to 42 matches per request.

Output is `{ "results": [{ "index": integer, "path": string, "output": string, "status": string, "error"?: string }] }`. `output` contains `path:line:match` rows. Each result corresponds to the request at the same index and reports its own error. Searching never advances the environment version.
