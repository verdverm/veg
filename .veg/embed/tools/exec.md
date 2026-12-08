`exec` executes shell scripts sequentially in the current session environment.

Input is `{ "requests": [{ "script": string }], "timeoutSeconds"?: integer }`. Each script runs with `/bin/sh -c` using `set -euo pipefail`, in the container produced by the previous script. Scripts therefore see earlier filesystem changes from the same call.

Output is `{ "results": [{ "index": integer, "exitCode": integer, "stdout": string, "stderr": string, "status": string, "error"?: string }] }`. Output and exit status are captured separately for each request. A nonzero exit code produces an error-status result but does not stop or reorder the batch. Infrastructure failures abort publication and identify the failing request index.

Only the final container is published, and the environment version advances once for the entire call. Output remains in tool history and is not copied into session state or a later system prompt.

`timeoutSeconds` bounds the whole batch and defaults to 300 (5 minutes).

When the batch is interrupted or times out, the response is `{ "results": [...], "status": "interrupted", "error": string }` covering only the requests that completed. No environment version is published and the environment stays at its previous state, so re-run from the first unfinished request.
