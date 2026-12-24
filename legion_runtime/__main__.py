"""Runs the Legion sandbox runtime with uvicorn.

Defaults to loopback only: the runtime holds the kernel signing key and the join record, so
it is not exposed to a network unless LEGION_HOST says so explicitly.
"""

from __future__ import annotations

import os

import uvicorn


def main() -> None:
    host = os.environ.get("LEGION_HOST", "127.0.0.1")
    port = int(os.environ.get("LEGION_PORT", "8000"))
    level = os.environ.get("LEGION_LOG_LEVEL", "info")
    uvicorn.run("legion_runtime.service:app", host=host, port=port, log_level=level, reload=False)


if __name__ == "__main__":
    main()
