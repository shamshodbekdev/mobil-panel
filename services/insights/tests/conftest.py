import time
import uuid

import jwt
import pytest
from httpx import ASGITransport, AsyncClient

from app.config import Settings
from app.db import Base
from app.hosting import HostingClient
from app.main import create_app

SECRET = "insights-test-secret-insights-test-se"
ME = "11111111-1111-1111-1111-111111111111"
MINE = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
THEIRS = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"


def token(sub: str = ME, **extra) -> str:
    claims = {
        "sub": sub,
        "token_type": "access",
        "iss": "xosting-auth",
        "aud": "xosting-api",
        "exp": int(time.time()) + 300,
        **extra,
    }
    return jwt.encode(claims, SECRET, algorithm="HS256")


@pytest.fixture
def settings(tmp_path) -> Settings:
    return Settings(
        database_url=f"sqlite+aiosqlite:///{tmp_path}/t.db",
        jwt_secret=SECRET,
        hosting_service_url="http://hosting",
        run_workers=False,
    )


@pytest.fixture
async def app(settings, respx_mock):
    accounts = {
        MINE: {"id": MINE, "user_id": ME, "panel_username": "uxs1a2b3c", "status": "active"},
        THEIRS: {
            "id": THEIRS,
            "user_id": str(uuid.uuid4()),
            "panel_username": "uxs9z8y7x",
            "status": "active",
        },
    }

    def handler(request):
        import httpx

        acc = accounts.get(request.url.path.rsplit("/", 1)[-1])
        return httpx.Response(200, json=acc) if acc else httpx.Response(404)

    respx_mock.get(url__regex=r"http://hosting/api/v1/hosting/accounts/.*").mock(side_effect=handler)
    application = create_app(settings, hosting=HostingClient("http://hosting"))
    async with application.state.db.engine.begin() as conn:
        await conn.run_sync(Base.metadata.create_all)
    yield application
    await application.state.db.dispose()


@pytest.fixture
async def client(app):
    async with AsyncClient(transport=ASGITransport(app=app), base_url="http://test") as c:
        yield c
