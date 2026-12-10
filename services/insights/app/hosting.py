"""Ownership check through hosting-service, as in the panel."""

import re
from dataclasses import dataclass

import httpx

from app.auth import Principal

_UUID = re.compile(r"^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
_PANEL_USER = re.compile(r"^[a-z][a-z0-9_]{2,31}$")


class AccountNotFound(Exception):
    pass


class HostingUnavailable(Exception):
    pass


@dataclass(frozen=True)
class Account:
    id: str
    panel_user: str


class HostingClient:
    def __init__(self, base_url: str, client: httpx.AsyncClient | None = None) -> None:
        self._base = base_url.rstrip("/")
        self._client = client or httpx.AsyncClient(timeout=10)

    async def get(self, who: Principal, account_id: str) -> Account:
        if not _UUID.match(account_id):
            raise AccountNotFound
        try:
            resp = await self._client.get(
                f"{self._base}/api/v1/hosting/accounts/{account_id}",
                headers={"Authorization": f"Bearer {who.token}", "Accept": "application/json"},
            )
        except httpx.HTTPError as exc:
            raise HostingUnavailable from exc
        if resp.status_code in (403, 404):
            raise AccountNotFound
        if resp.status_code != 200:
            raise HostingUnavailable(f"HTTP {resp.status_code}")
        data = resp.json()
        # staff may read anyone's account upstream; this is a customer view
        if str(data.get("user_id")) != who.user_id or not _PANEL_USER.match(data.get("panel_username") or ""):
            raise AccountNotFound
        return Account(id=account_id, panel_user=data["panel_username"])

    async def aclose(self) -> None:
        await self._client.aclose()
