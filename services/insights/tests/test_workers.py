import httpx
import pytest
from fakeredis import FakeAsyncRedis
from sqlalchemy import func, select

from app.consumer import Consumer, parse
from app.models import Activity, UsageSample
from app.sampler import Sampler, parse_users
from tests.conftest import ME, MINE

EVENT = {
    "v": "1",
    "ts": "2026-12-10T10:00:00Z",
    "user_id": ME,
    "account_id": MINE,
    "panel_user": "uxs1a2b3c",
    "action": "site.update",
    "target": "site.uz",
    "ok": "1",
    "error": "",
    "request_id": "r1",
    "ip": "1.2.3.4",
}


def test_parse_drops_malformed_entries():
    assert parse("1-0", EVENT)["action"] == "site.update"
    assert parse("1-0", {**EVENT, "v": "2"}) is None
    assert parse("1-0", {**EVENT, "user_id": "x"}) is None
    assert parse("1-0", {**EVENT, "action": ""}) is None
    assert parse("1-0", {**EVENT, "target": "x" * 5000})["target"] == "x" * 400


@pytest.fixture
async def redis():
    r = FakeAsyncRedis(decode_responses=True)
    yield r
    await r.aclose()


async def count(app) -> int:
    async with app.state.db.sessions() as s:
        return await s.scalar(select(func.count()).select_from(Activity))


async def test_consumer_stores_acknowledges_and_ignores_redelivery(app, redis):
    c = Consumer(redis, app.state.db.sessions, "panel.audit", "insights", "t1", block_ms=10)
    await c.ensure_group()
    await c.ensure_group()  # idempotent
    first = await redis.xadd("panel.audit", EVENT)
    await redis.xadd("panel.audit", {**EVENT, "action": "file.delete"})
    await redis.xadd("panel.audit", {"garbage": "1"})

    assert await c.step() == 3
    assert await count(app) == 2
    assert (await redis.xpending("panel.audit", "insights"))["pending"] == 0

    # the same entry delivered again (e.g. claimed after a crash) is stored once
    await c._store([(first, EVENT)])
    assert await count(app) == 2


async def test_unacknowledged_entries_are_taken_over(app, redis):
    c = Consumer(redis, app.state.db.sessions, "panel.audit", "insights", "new-name", block_ms=10)
    await c.ensure_group()
    await redis.xadd("panel.audit", EVENT)
    # delivered to a consumer that died before storing it
    await redis.xreadgroup("insights", "old-name", {"panel.audit": ">"}, count=10)
    assert await count(app) == 0
    assert await c.reclaim(min_idle_ms=0) == 1
    assert await count(app) == 1
    assert (await redis.xpending("panel.audit", "insights"))["pending"] == 0


USERS = {
    "doc": {
        "elem": [
            {
                "name": {"$": "uxs1a2b3c"},
                "quota_used": {"$": "321"},
                "quota_total": {"$": "10240"},
                "traff_used": "5",
            },
            {"name": {"$": "www-root"}, "quota_used": {"$": "1"}},
            {"name": {"$": "uxs9z8y7x"}, "quota_used": {}, "quota_total": {"$": "2048"}},
        ]
    }
}


def test_parse_users_keeps_hosting_users_only():
    rows = parse_users(USERS)
    assert [r["panel_user"] for r in rows] == ["uxs1a2b3c", "uxs9z8y7x"]
    assert rows[0]["disk_used_mb"] == 321 and rows[1]["disk_used_mb"] == 0


async def test_sampler_posts_credentials_in_the_body(app, respx_mock):
    route = respx_mock.post("https://panel:1500/ispmgr").mock(return_value=httpx.Response(200, json=USERS))
    async with httpx.AsyncClient() as http:
        s = Sampler(app.state.db.sessions, http, "https://panel:1500", "admin", "pw", 3600, 180, 400)
        assert await s.sample_once() == 2
    req = route.calls.last.request
    assert "authinfo" not in str(req.url)
    assert b"authinfo=admin%3Apw" in req.content
    async with app.state.db.sessions() as sess:
        assert await sess.scalar(select(func.count()).select_from(UsageSample)) == 2


async def test_sampler_refuses_an_error_document(app, respx_mock):
    respx_mock.post("https://panel:1500/ispmgr").mock(
        return_value=httpx.Response(200, json={"doc": {"error": {"$type": "access"}}})
    )
    async with httpx.AsyncClient() as http:
        s = Sampler(app.state.db.sessions, http, "https://panel:1500", "admin", "pw", 3600, 180, 400)
        with pytest.raises(RuntimeError):
            await s.sample_once()
