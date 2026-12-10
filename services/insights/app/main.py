import asyncio
import contextlib
import logging
import uuid
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from datetime import UTC, datetime, timedelta
from typing import Annotated

import httpx
from fastapi import Depends, FastAPI, HTTPException, Query, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from pydantic import BaseModel
from redis.asyncio import Redis
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.auth import CurrentPrincipal
from app.config import Settings, get_settings
from app.consumer import Consumer
from app.db import Database
from app.hosting import Account, AccountNotFound, HostingClient, HostingUnavailable
from app.models import Activity, UsageSample
from app.sampler import Sampler

log = logging.getLogger("insights")


class ActivityOut(BaseModel):
    id: int
    action: str
    target: str
    ok: bool
    error_code: str
    created_at: datetime


class ActivityPage(BaseModel):
    items: list[ActivityOut]
    next_before: int | None


class UsagePoint(BaseModel):
    at: datetime
    disk_used_mb: float
    disk_total_mb: float
    traffic_used_mb: float


class UsageHistory(BaseModel):
    items: list[UsagePoint]


def create_app(settings: Settings | None = None, *, hosting: HostingClient | None = None) -> FastAPI:
    settings = settings or get_settings()
    db = Database(settings.database_url)
    hosting_client = hosting or HostingClient(settings.hosting_service_url)

    @asynccontextmanager
    async def lifespan(_: FastAPI) -> AsyncIterator[None]:
        stop = asyncio.Event()
        tasks: list[asyncio.Task] = []
        redis = isp = None
        if settings.run_workers:
            redis = Redis.from_url(settings.redis_url, decode_responses=True)
            consumer = Consumer(
                redis, db.sessions, settings.audit_stream, settings.consumer_group, settings.consumer_name
            )
            tasks.append(asyncio.create_task(consumer.run(stop), name="audit-consumer"))
            if settings.ispmanager_url:
                isp = httpx.AsyncClient(timeout=60, verify=settings.ispmanager_verify_tls)
                sampler = Sampler(
                    db.sessions,
                    isp,
                    settings.ispmanager_url,
                    settings.ispmanager_username,
                    settings.ispmanager_password.get_secret_value(),
                    settings.sample_interval_seconds,
                    settings.activity_retention_days,
                    settings.usage_retention_days,
                )
                tasks.append(asyncio.create_task(sampler.run(stop), name="usage-sampler"))
        yield
        stop.set()
        for t in tasks:
            t.cancel()
        for t in tasks:
            with contextlib.suppress(asyncio.CancelledError):
                await t
        if redis is not None:
            await redis.aclose()
        if isp is not None:
            await isp.aclose()
        await hosting_client.aclose()
        await db.dispose()

    app = FastAPI(
        title="Xosting insights",
        version="1.0.0",
        lifespan=lifespan,
        docs_url=None,
        redoc_url=None,
        openapi_url=None,
    )
    app.state.db = db
    # request dependencies read the same settings the app was built with
    app.dependency_overrides[get_settings] = lambda: settings

    @app.exception_handler(HTTPException)
    async def http_error(_: Request, exc: HTTPException) -> JSONResponse:
        detail = exc.detail if isinstance(exc.detail, dict) else {"code": "error", "message": str(exc.detail)}
        return JSONResponse({"error": detail}, status_code=exc.status_code, headers=exc.headers)

    @app.exception_handler(RequestValidationError)
    async def validation_error(_: Request, exc: RequestValidationError) -> JSONResponse:
        details = {".".join(str(p) for p in e["loc"][1:]): e["msg"] for e in exc.errors()}
        return JSONResponse(
            {
                "error": {
                    "code": "validation_error",
                    "message": "Some fields are invalid.",
                    "details": details,
                }
            },
            status_code=400,
        )

    async def session() -> AsyncIterator[AsyncSession]:
        async for s in db.session():
            yield s

    async def owned_account(account_id: str, who: CurrentPrincipal) -> Account:
        try:
            return await hosting_client.get(who, account_id)
        except AccountNotFound as exc:
            raise HTTPException(
                404, {"code": "account_not_found", "message": "Hosting account not found."}
            ) from exc
        except HostingUnavailable as exc:
            raise HTTPException(503, {"code": "unavailable", "message": "Try again shortly."}) from exc

    Session = Annotated[AsyncSession, Depends(session)]
    Owned = Annotated[Account, Depends(owned_account)]

    @app.get("/healthz")
    async def healthz() -> dict:
        return {"ok": True}

    @app.get("/v1/accounts/{account_id}/activity", response_model=ActivityPage)
    async def activity(
        account: Owned,
        s: Session,
        limit: Annotated[int, Query(ge=1, le=100)] = 30,
        before: Annotated[int | None, Query(ge=1)] = None,
    ) -> ActivityPage:
        q = select(Activity).where(Activity.account_id == uuid.UUID(account.id))
        if before is not None:
            q = q.where(Activity.id < before)
        rows = (await s.scalars(q.order_by(Activity.id.desc()).limit(limit + 1))).all()
        more = len(rows) > limit
        rows = rows[:limit]
        return ActivityPage(
            items=[ActivityOut.model_validate(r, from_attributes=True) for r in rows],
            next_before=rows[-1].id if more else None,
        )

    @app.get("/v1/accounts/{account_id}/usage/history", response_model=UsageHistory)
    async def usage_history(
        account: Owned,
        s: Session,
        days: Annotated[int, Query(ge=1, le=365)] = 30,
    ) -> UsageHistory:
        since = datetime.now(UTC) - timedelta(days=days)
        rows = (
            await s.scalars(
                select(UsageSample)
                .where(UsageSample.panel_user == account.panel_user, UsageSample.sampled_at >= since)
                .order_by(UsageSample.sampled_at)
            )
        ).all()
        # at most one point per hour bucket on long ranges: a phone chart needs no more
        step = max(1, len(rows) // 400)
        return UsageHistory(
            items=[
                UsagePoint(
                    at=r.sampled_at,
                    disk_used_mb=r.disk_used_mb,
                    disk_total_mb=r.disk_total_mb,
                    traffic_used_mb=r.traffic_used_mb,
                )
                for r in rows[::step]
            ]
        )

    return app


def app_factory() -> FastAPI:
    logging.basicConfig(
        level=get_settings().log_level.upper(),
        format='{"time":"%(asctime)s","level":"%(levelname)s","service":"insights","msg":"%(message)s"}',
    )
    return create_app()
