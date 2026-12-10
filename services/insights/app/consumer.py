"""Reads the panel's audit stream into the activity table."""

import asyncio
import logging
import uuid
from datetime import UTC, datetime

from redis.asyncio import Redis
from redis.exceptions import ResponseError
from sqlalchemy.dialects.postgresql import insert as pg_insert
from sqlalchemy.dialects.sqlite import insert as sqlite_insert
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker

from app.models import Activity

log = logging.getLogger(__name__)


def _uuid(value: str) -> uuid.UUID | None:
    try:
        return uuid.UUID(value)
    except (ValueError, TypeError):
        return None


def parse(event_id: str, fields: dict[str, str]) -> dict | None:
    """Turns a stream entry into an activity row; malformed entries are dropped."""
    if fields.get("v") != "1":
        return None
    user_id, account_id = _uuid(fields.get("user_id", "")), _uuid(fields.get("account_id", ""))
    action = fields.get("action", "")
    if user_id is None or account_id is None or not action:
        return None
    try:
        created = datetime.fromisoformat(fields.get("ts", "").replace("Z", "+00:00"))
    except ValueError:
        created = datetime.now(UTC)
    return {
        "event_id": event_id,
        "user_id": user_id,
        "account_id": account_id,
        "panel_user": fields.get("panel_user", "")[:32],
        "action": action[:64],
        "target": fields.get("target", "")[:400],
        "ok": fields.get("ok") == "1",
        "error_code": fields.get("error", "")[:64],
        "request_id": fields.get("request_id", "")[:64],
        "ip": fields.get("ip", "")[:45],
        "created_at": created,
    }


class Consumer:
    def __init__(
        self,
        redis: Redis,
        sessions: async_sessionmaker[AsyncSession],
        stream: str,
        group: str,
        name: str,
        batch: int = 200,
        block_ms: int = 5000,
    ) -> None:
        self.redis, self.sessions = redis, sessions
        self.stream, self.group, self.name = stream, group, name
        self.batch, self.block_ms = batch, block_ms

    async def ensure_group(self) -> None:
        try:
            await self.redis.xgroup_create(self.stream, self.group, id="0", mkstream=True)
        except ResponseError as exc:
            if "BUSYGROUP" not in str(exc):
                raise

    async def _store(self, entries: list[tuple[str, dict[str, str]]]) -> None:
        rows = [r for r in (parse(i, f) for i, f in entries) if r is not None]
        if rows:
            async with self.sessions() as s:
                dialect = s.bind.dialect.name
                ins = pg_insert if dialect == "postgresql" else sqlite_insert
                await s.execute(
                    ins(Activity).values(rows).on_conflict_do_nothing(index_elements=["event_id"])
                )
                await s.commit()
        # acknowledged only once stored: a crash before this replays the batch
        await self.redis.xack(self.stream, self.group, *[i for i, _ in entries])

    async def step(self) -> int:
        """Reads and stores one batch of new entries."""
        resp = await self.redis.xreadgroup(
            self.group, self.name, {self.stream: ">"}, count=self.batch, block=self.block_ms
        )
        entries = [(eid, fields) for _, items in resp or [] for eid, fields in items if fields]
        if entries:
            await self._store(entries)
        return len(entries)

    async def reclaim(self, min_idle_ms: int) -> int:
        """Takes over entries delivered to any consumer (this one before a restart,
        or one that no longer exists) but not acknowledged for min_idle_ms."""
        start, total = "0-0", 0
        while True:
            cursor, claimed, *_ = await self.redis.xautoclaim(
                self.stream,
                self.group,
                self.name,
                min_idle_time=min_idle_ms,
                start_id=start,
                count=self.batch,
            )
            live = [(i, f) for i, f in claimed if f]
            gone = [i for i, f in claimed if not f]  # trimmed from the stream meanwhile
            if gone:
                await self.redis.xack(self.stream, self.group, *gone)
            if live:
                await self._store(live)
                total += len(live)
            if not claimed or cursor in ("0-0", start):
                return total
            start = cursor

    async def run(self, stop: asyncio.Event, reclaim_every: float = 300, min_idle_ms: int = 60_000) -> None:
        await self.ensure_group()
        loop = asyncio.get_running_loop()
        next_reclaim = 0.0
        while not stop.is_set():
            try:
                if loop.time() >= next_reclaim:
                    await self.reclaim(min_idle_ms)
                    next_reclaim = loop.time() + reclaim_every
                await self.step()
            except asyncio.CancelledError:
                raise
            except Exception:
                log.exception("audit consumer step failed")
                await asyncio.sleep(2)
