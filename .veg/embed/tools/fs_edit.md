`fs_edit` applies exact text replacements to files in the current session environment.

Input is `{ "requests": [{ "path": string, "edits": [{ "old": string, "new": string, "count"?: integer }] }] }`. Each request reads its file from one working container, applies its edits in order, and writes the result back to that container. Later requests for the same path see earlier edits from the same call.

For each edit, `old` must match exactly and `new` replaces it. `count` defaults to 1; the edit fails unless the actual number of matches equals `count`. Include enough context in `old` to make the intended replacement unambiguous.

On success, output is `{ "results": [{ "index": integer, "path": string, "content": string, "status": string, "error"?: string }] }`. `content` is the resulting file content for that request, returned directly. The final container is published once and the environment version advances once for the entire call. A failed edit aborts the batch before publication and identifies the failing request index. File content is not copied into session state or a later system prompt.
