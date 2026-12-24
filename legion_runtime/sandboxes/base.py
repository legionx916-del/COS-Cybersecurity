"""Base contract shared by the four sandboxes."""

from __future__ import annotations

from abc import ABC, abstractmethod
from dataclasses import dataclass
from typing import Any


@dataclass(frozen=True)
class SandboxMessage:
    """A message that reached a sandbox after crossing the bus."""

    event_id: str
    kind: str
    source: str
    payload: dict[str, Any]


class Sandbox(ABC):
    """One addressable sandbox in the Legion fabric.

    A sandbox does real work on the message it receives and returns a result dict. It has no
    authority to move the join record or to publish on another sandbox's behalf.
    """

    name: str = ""
    label: str = ""
    role: str = ""

    @abstractmethod
    def handle(self, message: SandboxMessage) -> dict[str, Any]:
        """Processes one crossing and returns the result that will be reported back."""

    def describe(self) -> dict[str, str]:
        return {"id": self.name, "label": self.label, "role": self.role}
