import uuid
from datetime import UTC, datetime, timedelta

from app.models import Activity, UsageSample
from tests.conftest import ME, MINE, THEIRS, token


def auth(sub: str = ME) -> dict:
    return {"Authorization": f"Bearer {token(sub)}"}


async def seed(app, n: int) -> None:
    async with app.state.db.sessions() as s:
        now = datetime.now(UTC)
        for i in range(n):
            s.add(
                Activity(
                    event_id=f"1-{i}",
                    user_id=uuid.UUID(ME),
                    account_id=uuid.UUID(MINE),
                    panel_user="uxs1a2b3c",
                    action="file.delete",
                    target=f"/www/{i}.php",
                    ok=i % 2 == 0,
                    error_code="" if i % 2 == 0 else "protected",
                    created_at=now + timedelta(seconds=i),
                )
            )
        s.add(
            Activity(
                event_id="2-0",
                user_id=uuid.uuid4(),
                account_id=uuid.UUID(THEIRS),
                panel_user="uxs9z8y7x",
                action="db.create",
                target="secret_db",
                ok=True,
                created_at=now,
            )
        )
        await s.commit()


async def test_requires_a_valid_access_token(client):
    assert (await client.get(f"/v1/accounts/{MINE}/activity")).status_code == 401
    r = await client.get(f"/v1/accounts/{MINE}/activity", headers={"Authorization": "Bearer nope"})
    assert r.status_code == 401
    assert r.json()["error"]["code"] == "token_not_valid"
    refresh = token(token_type="refresh")
    r = await client.get(f"/v1/accounts/{MINE}/activity", headers={"Authorization": f"Bearer {refresh}"})
    assert r.status_code == 401


async def test_activity_is_paged_newest_first(app, client):
    await seed(app, 45)
    r = await client.get(f"/v1/accounts/{MINE}/activity", headers=auth())
    assert r.status_code == 200
    page = r.json()
    assert len(page["items"]) == 30
    assert page["items"][0]["target"] == "/www/44.php"
    assert page["next_before"] is not None
    assert "ip" not in page["items"][0]

    r = await client.get(
        f"/v1/accounts/{MINE}/activity", params={"before": page["next_before"]}, headers=auth()
    )
    rest = r.json()
    assert len(rest["items"]) == 15
    assert rest["next_before"] is None
    assert all(i["action"] == "file.delete" for i in page["items"] + rest["items"])


async def test_other_customers_accounts_are_not_found(app, client):
    await seed(app, 1)
    r = await client.get(f"/v1/accounts/{THEIRS}/activity", headers=auth())
    assert r.status_code == 404
    assert r.json()["error"]["code"] == "account_not_found"
    r = await client.get("/v1/accounts/not-a-uuid/activity", headers=auth())
    assert r.status_code == 404


async def test_usage_history(app, client):
    now = datetime.now(UTC)
    async with app.state.db.sessions() as s:
        for d in range(40):
            s.add(
                UsageSample(
                    panel_user="uxs1a2b3c",
                    disk_used_mb=100 + d,
                    disk_total_mb=10240,
                    traffic_used_mb=d,
                    sampled_at=now - timedelta(days=40 - d),
                )
            )
        s.add(
            UsageSample(
                panel_user="uxs9z8y7x", disk_used_mb=9999, disk_total_mb=1, traffic_used_mb=0, sampled_at=now
            )
        )
        await s.commit()
    r = await client.get(f"/v1/accounts/{MINE}/usage/history", params={"days": 7}, headers=auth())
    assert r.status_code == 200
    items = r.json()["items"]
    assert 6 <= len(items) <= 8
    assert all(i["disk_total_mb"] == 10240 for i in items)
    assert items[-1]["disk_used_mb"] == 139

    r = await client.get(f"/v1/accounts/{MINE}/usage/history", params={"days": 9999}, headers=auth())
    assert r.status_code == 400
    assert r.json()["error"]["code"] == "validation_error"
