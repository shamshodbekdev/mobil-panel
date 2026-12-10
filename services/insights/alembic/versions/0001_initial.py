"""activity feed and usage samples

Revision ID: 0001
Revises:
Create Date: 2026-12-10
"""

import sqlalchemy as sa

from alembic import op

revision = "0001"
down_revision = None
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.create_table(
        "activity",
        sa.Column("id", sa.BigInteger(), primary_key=True),
        sa.Column("event_id", sa.String(40), nullable=False, unique=True),
        sa.Column("user_id", sa.Uuid(), nullable=False),
        sa.Column("account_id", sa.Uuid(), nullable=False),
        sa.Column("panel_user", sa.String(32), nullable=False),
        sa.Column("action", sa.String(64), nullable=False),
        sa.Column("target", sa.String(400), nullable=False),
        sa.Column("ok", sa.Boolean(), nullable=False),
        sa.Column("error_code", sa.String(64), nullable=False),
        sa.Column("request_id", sa.String(64), nullable=False),
        sa.Column("ip", sa.String(45), nullable=False),
        sa.Column("created_at", sa.DateTime(timezone=True), nullable=False),
    )
    op.create_index("ix_activity_account_created", "activity", ["account_id", "created_at"])
    op.create_table(
        "usage_samples",
        sa.Column("id", sa.BigInteger(), primary_key=True),
        sa.Column("panel_user", sa.String(32), nullable=False),
        sa.Column("disk_used_mb", sa.Float(), nullable=False),
        sa.Column("disk_total_mb", sa.Float(), nullable=False),
        sa.Column("traffic_used_mb", sa.Float(), nullable=False),
        sa.Column("sampled_at", sa.DateTime(timezone=True), server_default=sa.func.now(), nullable=False),
    )
    op.create_index("ix_usage_user_sampled", "usage_samples", ["panel_user", "sampled_at"])


def downgrade() -> None:
    op.drop_table("usage_samples")
    op.drop_table("activity")
