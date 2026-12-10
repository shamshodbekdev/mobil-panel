from functools import lru_cache

from pydantic import Field, SecretStr
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_file=None, extra="ignore")

    database_url: str = Field(description="postgresql+asyncpg://...")
    redis_url: str = "redis://localhost:6379/0"
    audit_stream: str = "panel.audit"
    consumer_group: str = "insights"
    consumer_name: str = "insights-1"

    jwt_secret: SecretStr
    jwt_issuer: str = "xosting-auth"
    jwt_audience: str = "xosting-api"

    hosting_service_url: str = "http://hosting-service:8000"

    ispmanager_url: str = ""
    ispmanager_username: str = ""
    ispmanager_password: SecretStr = SecretStr("")
    ispmanager_verify_tls: bool = False

    sample_interval_seconds: int = Field(default=3600, ge=60)
    activity_retention_days: int = Field(default=180, ge=7)
    usage_retention_days: int = Field(default=400, ge=30)

    run_workers: bool = True
    log_level: str = "info"


@lru_cache
def get_settings() -> Settings:
    return Settings()  # type: ignore[call-arg]
