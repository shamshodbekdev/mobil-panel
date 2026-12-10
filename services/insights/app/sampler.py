"""Samples disk and traffic of every hosting user from ISPmanager."""

import asyncio
import logging
import re
from datetime import UTC, datetime, timedelta

import httpx
from sqlalchemy import delete
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker

from app.models import Activity, UsageSample

log = logging.getLogger(__name__)

_USER = re.compile(r"^uxs[a-z0-9_]{1,29}$")


def _value(v: object) -> str:
    if isinstance(v, dict):
        return str(v.get("$", ""))
    return "" if v is None else str(v)


def _float(v: object) -> float:
    try:
        return float(_value(v))
    except ValueError:
        return 0.0


def parse_users(doc: dict) -> list[dict]:
    elems = doc.get("doc", {}).get("elem", [])
    if isinstance(elems, dict):
        elems = [elems]
    out = []
    for e in elems:
        name = _value(e.get("name"))
        if not _USER.match(name):
            continue
        out.append(
            {
                "panel_user": name,
                "disk_used_mb": _float(e.get("quota_used")),
                "disk_total_mb": _float(e.get("quota_total")),
                "traffic_used_mb": _float(e.get("traff_used")),
            }
        )
    return out


class Sampler:
    def __init__(
        self,
        sessions: async_sessionmaker[AsyncSession],
        client: httpx.AsyncClient,
        url: str,
        username: str,
        password: str,
        interval: int,
        activity_days: int,
        usage_days: int,
    ) -> None:
        self.sessions, self.client = sessions, client
        self.endpoint = url.rstrip("/") + "/ispmgr"
        self.auth = f"{username}:{password}"
        self.interval, self.activity_days, self.usage_days = interval, activity_days, usage_days

    async def fetch(self) -> list[dict]:
        # credentials go in the body, never in the URL (which may end up in logs)
        resp = await self.client.post(
            self.endpoint, data={"authinfo": self.auth, "func": "user", "out": "json", "lang": "en"}
        )
        resp.raise_for_status()
        doc = resp.json()
        if "error" in doc.get("doc", {}):
            raise RuntimeError("ISPmanager refused the user list")
        return parse_users(doc)

    async def sample_once(self) -> int:
        rows = await self.fetch()
        now = datetime.now(UTC)
        async with self.sessions() as s:
            s.add_all(UsageSample(sampled_at=now, **r) for r in rows)
            await s.execute(
                delete(UsageSample).where(UsageSample.sampled_at < now - timedelta(days=self.usage_days))
            )
            await s.execute(
                delete(Activity).where(Activity.created_at < now - timedelta(days=self.activity_days))
            )
            await s.commit()
        return len(rows)

    async def run(self, stop: asyncio.Event) -> None:
        while not stop.is_set():
            try:
                n = await self.sample_once()
                log.info("usage sampled", extra={"users": n})
            except asyncio.CancelledError:
                raise
            except Exception:
                log.exception("usage sampling failed")
            try:
                await asyncio.wait_for(stop.wait(), timeout=self.interval)
            except TimeoutError:
                pass
