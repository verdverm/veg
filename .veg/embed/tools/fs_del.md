`fs_del` removes files or directories from the current session environment.

Input is `{ "requests": [{ "path": string }] }`. Each path is statted and removed sequentially from one working container, so later requests see earlier deletions.

On success, output is `{ "results": [{ "index": integer, "path": string, "status": string, "error"?: string }] }`, with one result per request at the same index. The final container is published once and the environment version advances once for the entire call. A missing path or other failure aborts the batch before publication and identifies the failing request index. Deletion does not write file content into session state.
