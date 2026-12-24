"""AES-256-GCM provider key vault.

Keys are encrypted at rest with a locally generated master key. Nothing here
ever writes a plaintext provider key to disk, and only `load_keys()` decrypts.
"""

import base64
import json
import os
import stat
import tempfile
import threading

from cryptography.hazmat.primitives.ciphers.aead import AESGCM

_VALID_KEY_SIZES = (16, 24, 32)
_MASTER_LOCK = threading.Lock()
_MASTER_CACHE = None
_STORE_LOCK = threading.RLock()

REPO_ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def _resolve_home():
    """COS_HOME wins; otherwise the legacy Termux layout; otherwise this repo."""
    explicit = os.environ.get("COS_HOME")
    if explicit:
        return os.path.expanduser(explicit)
    legacy = os.path.expanduser("~/COS-Cybersecurity")
    if os.path.isdir(legacy):
        return legacy
    return REPO_ROOT


VAULT_DIR = os.path.join(_resolve_home(), "keyvault")
KEY_PATH = os.path.join(VAULT_DIR, "master.key")
DATA_PATH = os.path.join(VAULT_DIR, "keys.enc.json")


def _ensure_vault_dir():
    os.makedirs(VAULT_DIR, exist_ok=True)
    try:
        os.chmod(VAULT_DIR, stat.S_IRWXU)  # 700: owner only
    except (OSError, NotImplementedError):
        pass


def _read_master_key():
    """Read the master key, or None if it is absent or the wrong size."""
    if not os.path.exists(KEY_PATH):
        return None
    with open(KEY_PATH, "rb") as f:
        key = f.read()
    if len(key) not in _VALID_KEY_SIZES:
        return None
    return key


def _write_master_key(key):
    """Write atomically so a concurrent reader never sees a partial key."""
    _ensure_vault_dir()
    fd, tmp_path = tempfile.mkstemp(dir=VAULT_DIR, prefix=".master.", suffix=".tmp")
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(key)
        try:
            os.chmod(tmp_path, stat.S_IRUSR | stat.S_IWUSR)  # 600
        except (OSError, NotImplementedError):
            pass
        os.replace(tmp_path, KEY_PATH)
    finally:
        if os.path.exists(tmp_path):
            os.unlink(tmp_path)


def _load_or_create_master_key():
    """Thread-safe, atomic master key load/create. Cached for the process."""
    global _MASTER_CACHE
    if _MASTER_CACHE is not None:
        return _MASTER_CACHE

    with _MASTER_LOCK:
        if _MASTER_CACHE is not None:
            return _MASTER_CACHE

        key = _read_master_key()
        if key is None:
            # Missing or corrupt: any ciphertext under a corrupt key is already
            # unrecoverable, so replace it with a fresh 256-bit key.
            key = AESGCM.generate_key(bit_length=256)
            _write_master_key(key)

        _MASTER_CACHE = key
        return key


def _load_encrypted_store():
    """Read the store. A partially written file reads as empty rather than raising."""
    if not os.path.exists(DATA_PATH):
        return {}
    try:
        with open(DATA_PATH) as f:
            data = json.load(f)
    except (json.JSONDecodeError, OSError, ValueError):
        return {}
    return data if isinstance(data, dict) else {}


def _save_encrypted_store(store):
    """Atomic replace: readers see either the old store or the new one."""
    _ensure_vault_dir()
    fd, tmp_path = tempfile.mkstemp(dir=VAULT_DIR, prefix=".keys.", suffix=".tmp")
    try:
        with os.fdopen(fd, "w") as f:
            json.dump(store, f)
        try:
            os.chmod(tmp_path, stat.S_IRUSR | stat.S_IWUSR)
        except (OSError, NotImplementedError):
            pass
        os.replace(tmp_path, DATA_PATH)
    finally:
        if os.path.exists(tmp_path):
            os.unlink(tmp_path)


def save_key(provider, plaintext_key):
    aesgcm = AESGCM(_load_or_create_master_key())
    nonce = os.urandom(12)
    ciphertext = aesgcm.encrypt(nonce, plaintext_key.encode(), None)
    with _STORE_LOCK:
        store = _load_encrypted_store()
        store[provider] = {
            "nonce": base64.b64encode(nonce).decode(),
            "ciphertext": base64.b64encode(ciphertext).decode(),
        }
        _save_encrypted_store(store)


def load_keys():
    """Decrypted {provider: key} dict — internal use by providers.py only."""
    aesgcm = AESGCM(_load_or_create_master_key())
    result = {}
    with _STORE_LOCK:
        store = _load_encrypted_store()
    for provider, blob in store.items():
        try:
            nonce = base64.b64decode(blob["nonce"])
            ciphertext = base64.b64decode(blob["ciphertext"])
            result[provider] = aesgcm.decrypt(nonce, ciphertext, None).decode()
        except Exception:
            continue
    return result


def list_configured_providers():
    """Provider names WITHOUT decrypting — safe for status displays/logs/API responses."""
    with _STORE_LOCK:
        return list(_load_encrypted_store().keys())


def delete_key(provider):
    with _STORE_LOCK:
        store = _load_encrypted_store()
        if provider in store:
            del store[provider]
            _save_encrypted_store(store)
            return True
        return False
