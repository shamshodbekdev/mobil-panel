import uuid
from datetime import datetime

from sqlalchemy import BigInteger, Boolean, DateTime, Float, Index, Integer, String, Uuid, func
from sqlalchemy.orm import Mapped, mapped_column

from app.db import Base


class Activity(Base):
    """One change a customer made through the panel."""

    __tablename__ = "activity"

    id: Mapped[int] = mapped_column(BigInteger().with_variant(Integer, "sqlite"), primary_key=True)
    # the stream entry id makes consumption idempotent: a redelivered event is ignored
    event_id: Mapped[str] = mapped_column(String(40), unique=True)
    user_id: Mapped[uuid.UUID] = mapped_column(Uuid)
    account_id: Mapped[uuid.UUID] = mapped_column(Uuid)
    panel_user: Mapped[str] = mapped_column(String(32))
    action: Mapped[str] = mapped_column(String(64))
    target: Mapped[str] = mapped_column(String(400))
    ok: Mapped[bool] = mapped_column(Boolean)
    error_code: Mapped[str] = mapped_column(String(64), default="")
    request_id: Mapped[str] = mapped_column(String(64), default="")
    ip: Mapped[str] = mapped_column(String(45), default="")
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True))

    __table_args__ = (Index("ix_activity_account_created", "account_id", "created_at"),)


class UsageSample(Base):
    """Disk and traffic of one panel user at one point in time."""

    __tablename__ = "usage_samples"

    id: Mapped[int] = mapped_column(BigInteger().with_variant(Integer, "sqlite"), primary_key=True)
    panel_user: Mapped[str] = mapped_column(String(32))
    disk_used_mb: Mapped[float] = mapped_column(Float)
    disk_total_mb: Mapped[float] = mapped_column(Float)
    traffic_used_mb: Mapped[float] = mapped_column(Float)
    sampled_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), server_default=func.now())

    __table_args__ = (Index("ix_usage_user_sampled", "panel_user", "sampled_at"),)
