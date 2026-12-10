"""Access-token verification, the same rules as the Go services."""

from dataclasses import dataclass
from typing import Annotated

import jwt
from fastapi import Depends, HTTPException, Request, status

from app.config import Settings, get_settings


@dataclass(frozen=True)
class Principal:
    user_id: str
    token: str


def _unauthorized(code: str, message: str) -> HTTPException:
    return HTTPException(
        status.HTTP_401_UNAUTHORIZED,
        detail={"code": code, "message": message},
        headers={"WWW-Authenticate": 'Bearer realm="xosting"'},
    )


def principal(request: Request, settings: Annotated[Settings, Depends(get_settings)]) -> Principal:
    header = request.headers.get("authorization", "")
    if header[:7].lower() != "bearer " or not header[7:].strip():
        raise _unauthorized("not_authenticated", "Authentication is required.")
    token = header[7:].strip()
    try:
        claims = jwt.decode(
            token,
            settings.jwt_secret.get_secret_value(),
            algorithms=["HS256"],
            audience=settings.jwt_audience,
            issuer=settings.jwt_issuer,
            leeway=10,
            options={"require": ["exp", "sub", "iss", "aud"]},
        )
    except jwt.PyJWTError as exc:
        raise _unauthorized("token_not_valid", "The access token is invalid or expired.") from exc
    if claims.get("token_type") != "access":
        raise _unauthorized("token_not_valid", "The access token is invalid or expired.")
    return Principal(user_id=str(claims["sub"]), token=token)


CurrentPrincipal = Annotated[Principal, Depends(principal)]
