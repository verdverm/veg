`fs_list` lists directory entries directly from the current session environment.

Input is `{ "requests": [{ "path": string }] }`. Paths are evaluated in request order.

Output is `{ "results": [{ "index": integer, "path": string, "output": string, "status": string, "error"?: string }] }`. `output` contains the ordered directory listing, one entry per line. Each result corresponds to the request at the same index and reports its own error. Listing never advances the environment version.
