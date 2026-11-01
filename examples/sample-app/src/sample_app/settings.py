from pydantic import Field
from pydantic_settings import BaseSettings, SettingsConfigDict

from sample_app.constants import DEFAULT_JWKS_CACHE_SECONDS, DEFAULT_LEEWAY_SECONDS


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_prefix="SAMPLE_APP_")

    jwks_url: str = "http://core:8080/.well-known/jwks.json"
    issuer: str = "thomas-core"
    audience: str = "unset"
    leeway_seconds: int = Field(default=DEFAULT_LEEWAY_SECONDS, ge=0, le=DEFAULT_LEEWAY_SECONDS)
    jwks_cache_seconds: int = Field(default=DEFAULT_JWKS_CACHE_SECONDS, gt=0)
