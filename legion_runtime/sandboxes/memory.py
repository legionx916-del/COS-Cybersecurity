"""Memory sandbox: durable rows in SQLite.

The memory sandbox is the only place a crossing is written down with its body. It keeps a
real table on disk, returns the row id it inserted and the current row count, so a crossing
that claims to be remembered can be checked against the database afterwards.
"""

from __future__ import annotations

import hashlib
import json
import os
import sqlite3
import threading
import time

from .base import Sandbox, SandboxMessage

SCHEMA = """
CREATE TABLE IF NOT EXISTS legion_memory (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    source TEXT NOT NULL,
    digest TEXT NOT NULL,
    body TEXT NOT NULL,
    written_at REAL NOT NULL
);
CREATE INDEX IF NOT EXISTS legion_memory_event ON legion_memory(event_id);
"""


class MemorySandbox(Sandbox):
    name = "memory"
    label = "Memory"
    role = "Durable write of a crossing and its payload digest"

    def __init__(self, database_path: str) -> None:
        self._path = database_path
        self._lock = threading.Lock()
        directory = os.path.dirname(os.path.abspath(database_path))
        os.makedirs(directory, mode=0o700, exist_ok=True)
        with self._connect() as connection:
            connection.executescript(SCHEMA)

    def _connect(self) -> sqlite3.Connection:
        return sqlite3.connect(self._path, timeout=5.0)

    def handle(self, message: SandboxMessage) -> dict[str, object]:
        body = json.dumps(message.payload, sort_keys=True, separators=(",", ":"), default=str)
        digest = hashlib.sha256(body.encode("utf-8")).hexdigest()
        written_at = time.time()

        with self._lock:
            with self._connect() as connection:
                cursor = connection.execute(
                    "INSERT INTO legion_memory (event_id, kind, source, digest, body, written_at) VALUES (?, ?, ?, ?, ?, ?)",
                    (message.event_id, message.kind, message.source, digest, body, written_at),
                )
                row_id = int(cursor.lastrowid)
                rows = int(connection.execute("SELECT COUNT(*) FROM legion_memory").fetchone()[0])

        return {
            "row_id": row_id,
            "rows": rows,
            "digest": digest,
            "written_at": written_at,
            "from": message.source,
        }
