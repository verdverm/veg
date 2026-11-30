`fs_write` adds or overwrites files in the current session environment.

Input is `{ "requests": [{ "path": string, "content": string }] }`. Writes apply sequentially to one working container, so later requests see earlier writes from the same call.

On success, output is `{ "results": [{ "index": integer, "path": string, "status": string, "error"?: string }] }`, with one result per request at the same index. The final container is published once and the environment version advances once for the entire call. A failed request aborts the batch before publication and identifies the failing request index. File content is not copied into session state or a later system prompt.
