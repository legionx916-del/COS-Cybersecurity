"""COS-QVM sandbox: a two-qubit statevector run.

The gate sequence is real linear algebra over complex amplitudes: the payload digest picks
a Bloch angle, the state is prepared on qubit 0, Hadamard is applied, then a controlled-NOT
entangles the pair. The probabilities returned are the measured ones, with the norm check
reported alongside so a caller can see the arithmetic held.
"""

from __future__ import annotations

import cmath
import hashlib
import json
import math

from .base import Sandbox, SandboxMessage


def _prepare_state(theta: float, phi: float) -> list[complex]:
    alpha = complex(math.cos(theta / 2.0), 0.0)
    beta = cmath.exp(1j * phi) * math.sin(theta / 2.0)
    return [alpha, beta, 0j, 0j]


def _hadamard_qubit_zero(state: list[complex]) -> list[complex]:
    factor = 1.0 / math.sqrt(2.0)
    out = [0j, 0j, 0j, 0j]
    for control in (0, 1):
        a0 = state[control * 2 + 0]
        a1 = state[control * 2 + 1]
        out[control * 2 + 0] = (a0 + a1) * factor
        out[control * 2 + 1] = (a0 - a1) * factor
    return out


def _cnot_zero_controls_one(state: list[complex]) -> list[complex]:
    out = [0j, 0j, 0j, 0j]
    for index, amplitude in enumerate(state):
        qubit_zero = index & 1
        target = index ^ 2 if qubit_zero else index
        out[target] += amplitude
    return out


class CosQVMSandbox(Sandbox):
    name = "cos_qvm"
    label = "COS-QVM"
    role = "Deterministic statevector evaluation of a crossing"

    def handle(self, message: SandboxMessage) -> dict[str, object]:
        canonical = json.dumps(message.payload, sort_keys=True, separators=(",", ":"), default=str).encode("utf-8")
        digest = hashlib.sha256(canonical).digest()

        theta = (digest[0] / 255.0) * math.pi
        phi = (digest[1] / 255.0) * 2.0 * math.pi

        prepared = _prepare_state(theta, phi)
        after_h = _hadamard_qubit_zero(prepared)
        after_cnot = _cnot_zero_controls_one(after_h)

        probabilities = {format(index, "02b"): round(abs(amplitude) ** 2, 6) for index, amplitude in enumerate(after_cnot)}
        norm = math.sqrt(sum(abs(amplitude) ** 2 for amplitude in after_cnot))
        measurement = max(probabilities, key=probabilities.get)

        return {
            "qubits": 2,
            "gates": ["prepare(theta, phi)", "H(q0)", "CNOT(q0, q1)"],
            "theta": round(theta, 6),
            "phi": round(phi, 6),
            "probabilities": probabilities,
            "amplitude_norm": round(norm, 9),
            "normalized": abs(norm - 1.0) < 1e-9,
            "measurement": measurement,
            "from": message.source,
        }
