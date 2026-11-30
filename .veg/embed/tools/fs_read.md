`fs_read` reads files directly from the current session environment.

Input is `{ "requests": [{ "path": string, "startLine"?: integer, "endLine"?: integer }] }`. Requests run in order. Lines are one-based and inclusive; `startLine` defaults to 1 and an omitted `endLine` reads up to 2000 lines. At most 2000 lines are returned per request.

Output is `{ "results": [{ "index": integer, "path": string, "content"?: string, "startLine"?: integer, "endLine"?: integer, "truncated"?: boolean, "status": string, "error"?: string }] }`. Each result has the same index as its request. `content` is direct tool-result content, `truncated` reports whether more lines remain, and an item-level failure is reported in that item's `error`. Reads never advance the environment version.
