"""HTTP and WebSocket surface for the Legion sandbox runtime.

One WebSocket endpoint serves the tesseract: ``/ws/legion`` sends a snapshot on connect (so a
late client starts from the true join state and the current epoch), then streams every real
crossing event. The REST routes expose the same operations for curl and for the Next.js API
layer, and both paths go through the same router and the same kernel.

Nothing here invents traffic. Events exist only when a caller dispatches a message across two
joined sandboxes or when the kernel commits a join, and the frontend renders exactly those.
"""

from __future__ import annotations

import asyncio
import json
import logging
import os
import threading
import uuid
from contextlib import asynccontextmanager, suppress
from typing import Any

from fastapi import FastAPI, HTTPException, WebSocket, WebSocketDisconnect
from pydantic import BaseModel, Field

from .event_bus import EpochWindow, EventBus, LegionEvent
from .join_state import SANDBOXES, JoinRejected, JoinStateStore
from .kernel import CONSTITUTION, KernelDecision, SafetyKernel
from .sandbox_router import RouteRejected, SandboxRouter
from .sandboxes.cos_qvm import CosQVMSandbox
from .sandboxes.inference import InferenceSandbox
from .sandboxes.memory import MemorySandbox
from .sandboxes.trinity import TrinitySandbox

log = logging.getLogger("legion.service")

STATE_DIR = os.environ.get(
    "LEGION_STATE_DIR",
    os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), ".legion-state"),
)


class Hub:
    """Fan-out of messages to connected tesseract clients."""

    def __init__(self) -> None:
        self._lock = threading.Lock()
        self._queues: dict[str, asyncio.Queue[dict[str, Any]]] = {}

    def register(self, client_id: str) -> asyncio.Queue[dict[str, Any]]:
        queue: asyncio.Queue[dict[str, Any]] = asyncio.Queue(maxsize=512)
        with self._lock:
            self._queues[client_id] = queue
        return queue

    def unregister(self, client_id: str) -> None:
        with self._lock:
            self._queues.pop(client_id, None)

    @property
    def clients(self) -> int:
        with self._lock:
            return len(self._queues)

    def submit(self, message: dict[str, Any]) -> None:
        with self._lock:
            queues = list(self._queues.values())
        for queue in queues:
            try:
                queue.put_nowait(message)
            except asyncio.QueueFull:
                log.warning("client queue full, dropped a %s message", message.get("type"))


class Runtime:
    """Owns the bus, the kernel, the join record, the router and the sandboxes."""

    def __init__(self, state_dir: str) -> None:
        self.bus = EventBus()
        self.store = JoinStateStore()
        self.kernel = SafetyKernel(state_dir=state_dir, bus=self.bus)
        self.kernel.bind(self.store)
        self.sandboxes = {
            "trinity": TrinitySandbox(),
            "inference": InferenceSandbox(),
            "cos_qvm": CosQVMSandbox(),
            "memory": MemorySandbox(os.path.join(state_dir, "legion.db")),
        }
        self.router = SandboxRouter(bus=self.bus, join_state=self.store, sandboxes=self.sandboxes)
        self.hub = Hub()
        self._unsubscribe = self.bus.subscribe(
            lambda event: self.hub.submit({"type": "event", "event": event.as_dict()})
        )

    def shutdown(self) -> None:
        self._unsubscribe()

    def sandbox_descriptors(self) -> list[dict[str, str]]:
        return self.router.describe()

    def decide(
        self,
        *,
        action: str,
        sandbox: str,
        actor: str,
        channel: str,
        rationale: str,
        human_approved: bool,
    ) -> dict[str, Any]:
        decision = self.kernel.decide(
            action=action,
            sandbox=sandbox,
            actor=actor,
            channel=channel,
            rationale=rationale,
            human_approved=human_approved,
        )
        if not decision.allow:
            return {
                "ok": False,
                "decision": decision.as_dict(),
                "join": self.store.current().as_dict(),
                "error": {"code": decision.code, "message": decision.reason},
            }
        try:
            state = self.kernel.commit(decision)
        except JoinRejected as exc:
            return {
                "ok": False,
                "decision": decision.as_dict(),
                "join": self.store.current().as_dict(),
                "error": {"code": exc.code, "message": exc.message},
            }

        message = {"type": "join", "join": state.as_dict(), "decision": decision.as_dict()}
        self.hub.submit(message)
        return {"ok": True, "join": state.as_dict(), "decision": decision.as_dict(), "error": None}

    def decide_all(
        self,
        *,
        action: str,
        actor: str,
        channel: str,
        rationale: str,
        human_approved: bool,
    ) -> dict[str, Any]:
        results = [
            self.decide(
                action=action,
                sandbox=sandbox,
                actor=actor,
                channel=channel,
                rationale=rationale,
                human_approved=human_approved,
            )
            for sandbox in SANDBOXES
        ]
        return {
            "ok": all(result["ok"] for result in results),
            "results": results,
            "join": self.store.current().as_dict(),
        }


RUNTIME: Runtime | None = None


def runtime() -> Runtime:
    if RUNTIME is None:
        raise HTTPException(status_code=503, detail={"code": "RUNTIME_NOT_READY", "message": "the sandbox runtime is still starting"})
    return RUNTIME


@asynccontextmanager
async def lifespan(_: FastAPI):
    global RUNTIME
    RUNTIME = Runtime(state_dir=STATE_DIR)
    log.info("legion runtime online: state at %s", STATE_DIR)
    try:
        yield
    finally:
        RUNTIME.shutdown()
        RUNTIME = None


app = FastAPI(title="Legion sandbox runtime", version="1.0.0", lifespan=lifespan)


class DispatchBody(BaseModel):
    source: str = Field(..., description="sandbox the message leaves")
    target: str = Field(..., description="sandbox the message enters")
    kind: str = Field("message", description="event type recorded on the bus")
    payload: dict[str, Any] = Field(default_factory=dict)
    actor: str = "operator"
    channel: str = "human"


class DecisionBody(BaseModel):
    sandbox: str
    action: str = Field("join", description="join, split, join_sandbox or split_sandbox")
    actor: str = "operator"
    channel: str = "human"
    rationale: str = ""
    human_approved: bool = False


class DecisionAllBody(BaseModel):
    action: str = Field("join", description="join or split")
    actor: str = "operator"
    channel: str = "human"
    rationale: str = ""
    human_approved: bool = False


def normalize_action(action: str) -> str:
    if action in ("join", "join_sandbox"):
        return "join_sandbox"
    if action in ("split", "split_sandbox"):
        return "split_sandbox"
    raise HTTPException(status_code=400, detail={"code": "ACTION_UNKNOWN", "message": f"{action} is not a join or a split"})


@app.get("/health")
async def health() -> dict[str, Any]:
    current = runtime()
    state = current.store.current()
    return {
        "status": "online",
        "epoch": current.bus.epoch,
        "phase": state.phase(),
        "clients": current.hub.clients,
        "kernel_key_fingerprint": current.kernel.key_fingerprint,
    }


@app.get("/legion/state")
async def legion_state() -> dict[str, Any]:
    current = runtime()
    return {
        "epoch": current.bus.epoch,
        "join": current.store.current().as_dict(),
        "sandboxes": current.sandbox_descriptors(),
        "kernel": {
            "key_fingerprint": current.kernel.key_fingerprint,
            "constitution": {"version": CONSTITUTION["version"], "laws": CONSTITUTION["laws"]},
        },
        "bus": current.bus.snapshot(40),
        "ledger": current.kernel.ledger(25),
    }


@app.get("/legion/events")
async def legion_events(limit: int = 50) -> dict[str, Any]:
    current = runtime()
    return current.bus.snapshot(max(1, min(limit, 200)))


@app.post("/legion/dispatch")
async def legion_dispatch(body: DispatchBody) -> dict[str, Any]:
    current = runtime()
    try:
        return current.router.dispatch(
            source=body.source,
            target=body.target,
            kind=body.kind,
            payload=body.payload,
            actor=body.actor,
            channel=body.channel,
        )
    except RouteRejected as exc:
        raise HTTPException(status_code=exc.status, detail=exc.as_dict()) from exc


@app.post("/legion/join")
async def legion_join(body: DecisionBody) -> dict[str, Any]:
    current = runtime()
    return current.decide(
        action=normalize_action(body.action),
        sandbox=body.sandbox,
        actor=body.actor,
        channel=body.channel,
        rationale=body.rationale,
        human_approved=body.human_approved,
    )


@app.post("/legion/join-all")
async def legion_join_all(body: DecisionAllBody) -> dict[str, Any]:
    current = runtime()
    return current.decide_all(
        action=normalize_action(body.action),
        actor=body.actor,
        channel=body.channel,
        rationale=body.rationale,
        human_approved=body.human_approved,
    )


async def handle_socket_message(current: Runtime, websocket: WebSocket, message: dict[str, Any]) -> None:
    kind = str(message.get("type", ""))

    if kind == "ping":
        await websocket.send_json({"type": "pong", "epoch": current.bus.epoch})
        return

    if kind == "dispatch":
        source = str(message.get("source", ""))
        target = str(message.get("target", ""))
        payload = message.get("payload")
        if not isinstance(payload, dict):
            payload = {"text": str(message.get("text", ""))}
        try:
            result = current.router.dispatch(
                source=source,
                target=target,
                kind=str(message.get("kind", "message")) or "message",
                payload=payload,
                actor=str(message.get("actor", "operator")),
                channel=str(message.get("channel", "human")),
            )
            await websocket.send_json({"type": "dispatch_result", **result})
        except RouteRejected as exc:
            await websocket.send_json({"type": "refusal", **exc.as_dict(), "source": source, "target": target})
        return

    if kind in ("join", "split"):
        result = current.decide(
            action="join_sandbox" if kind == "join" else "split_sandbox",
            sandbox=str(message.get("sandbox", "")),
            actor=str(message.get("actor", "operator")),
            channel=str(message.get("channel", "human")),
            rationale=str(message.get("rationale", "")),
            human_approved=bool(message.get("human_approved", False)),
        )
        await websocket.send_json({"type": "join_result", **result})
        return

    if kind in ("join_all", "split_all"):
        result = current.decide_all(
            action="join_sandbox" if kind == "join_all" else "split_sandbox",
            actor=str(message.get("actor", "operator")),
            channel=str(message.get("channel", "human")),
            rationale=str(message.get("rationale", "")),
            human_approved=bool(message.get("human_approved", False)),
        )
        await websocket.send_json({"type": "join_all_result", **result})
        return

    await websocket.send_json(
        {
            "type": "refusal",
            "code": "MESSAGE_UNKNOWN",
            "message": f"{kind or 'unnamed'} is not a supported socket message",
        }
    )


@app.websocket("/ws/legion")
async def legion_socket(websocket: WebSocket) -> None:
    current = RUNTIME
    if current is None:
        await websocket.close(code=1013)
        return

    await websocket.accept()
    client_id = f"client_{uuid.uuid4().hex[:10]}"
    queue = current.hub.register(client_id)
    window = EpochWindow(client_id)
    state = current.store.current()
    snapshot = current.bus.snapshot(40)
    window.seed(snapshot["epoch"])

    await websocket.send_json(
        {
            "type": "snapshot",
            "epoch": snapshot["epoch"],
            "published": snapshot["published"],
            "events": snapshot["events"],
            "join": state.as_dict(),
            "sandboxes": current.sandbox_descriptors(),
            "kernel": {
                "key_fingerprint": current.kernel.key_fingerprint,
                "constitution": {"version": CONSTITUTION["version"], "laws": CONSTITUTION["laws"]},
            },
        }
    )

    async def pump() -> None:
        while True:
            message = await queue.get()
            if message.get("type") == "event":
                try:
                    event = LegionEvent.from_dict(message["event"])
                except Exception:
                    log.exception("malformed event on the hub")
                    continue
                if not window.accept(event):
                    await websocket.send_json(
                        {
                            "type": "dropped",
                            "event_id": event.event_id,
                            "epoch": event.epoch,
                            "reason": "out_of_order",
                            "last_epoch": window.last_epoch,
                        }
                    )
                    continue
            await websocket.send_json(message)

    pump_task = asyncio.create_task(pump())
    try:
        while True:
            raw = await websocket.receive_text()
            try:
                message = json.loads(raw)
            except json.JSONDecodeError:
                await websocket.send_json({"type": "refusal", "code": "MESSAGE_MALFORMED", "message": "socket messages must be JSON"})
                continue
            if not isinstance(message, dict):
                await websocket.send_json({"type": "refusal", "code": "MESSAGE_MALFORMED", "message": "socket messages must be JSON objects"})
                continue
            await handle_socket_message(current, websocket, message)
    except WebSocketDisconnect:
        log.info("client %s disconnected", client_id)
    except RuntimeError:
        log.info("client %s closed the socket while a send was in flight", client_id)
    finally:
        pump_task.cancel()
        with suppress(asyncio.CancelledError):
            await pump_task
        current.hub.unregister(client_id)
