"""Section 6 — Safe Connection Mesh: architect presence verification.

The mesh stays locked until the architect signs the session token with the
Sacramento root key (HMAC-SHA256, constant-time compare). Nothing reaches the
Semantic Firewall until that check passes.
"""

import hashlib
import hmac
import os


class SafeConnectionMesh:
    def __init__(self, architect_key: str):
        self.secret = architect_key.encode()
        self.is_locked = True

    def verify_architect_presence(self, session_token: str, signature: str) -> bool:
        """
        The 'Connection' must sign every session start.
        Ensures Architect Lopez is at the Sacramento Hub.
        """
        expected_sig = hmac.new(self.secret, session_token.encode(), hashlib.sha256).hexdigest()
        if hmac.compare_digest(expected_sig, signature):
            self.is_locked = False
            return True
        return False

    def require_unlocked(self) -> None:
        if self.is_locked:
            raise PermissionError("mesh is locked: architect presence not verified")


def sign_session(architect_key: str, session_token: str) -> str:
    """Helper used by the hub side to produce the signature."""
    return hmac.new(architect_key.encode(), session_token.encode(), hashlib.sha256).hexdigest()


if __name__ == "__main__":
    key = os.environ.get("COS_ARCHITECT_KEY", "SACRAMENTO_ROOT_KEY_04")
    token = "session-2026-05-28"
    mesh = SafeConnectionMesh(architect_key=key)
    assert mesh.is_locked
    assert mesh.verify_architect_presence(token, sign_session(key, token))
    assert not mesh.is_locked
    print("[PASSED] Connection Verified. Architect Lopez Present.")
