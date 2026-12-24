from datetime import datetime
from typing import Annotated, Any, Final, Literal
from uuid import UUID

from pydantic import BaseModel, ConfigDict, Field, SecretStr, StrictInt, StringConstraints
from pydantic.alias_generators import to_camel

from thomas_ragx.kb.model import DownloadLink, KbFile, KnowledgeBase, Org, UploadTicket

NAME_MAX_LENGTH: Final = 200
ImportExtension = Literal["md", "xlsx"]
DisplayName = Annotated[
    str, StringConstraints(strip_whitespace=True, min_length=1, max_length=NAME_MAX_LENGTH)
]


class CamelModel(BaseModel):
    # Unknown fields are rejected so a body cannot smuggle another org or KB.
    model_config = ConfigDict(alias_generator=to_camel, populate_by_name=True, extra="forbid")


class OrgProvisionRequest(CamelModel):
    name: DisplayName
    external_parsing: bool
    settings_version: StrictInt = Field(gt=0)


class KnowledgeBaseRename(CamelModel):
    name: DisplayName


class KnowledgeBaseWrite(KnowledgeBaseRename):
    describe_images: bool = False
    embedding_dimensions: StrictInt | None = Field(default=None, gt=0)


class OrgResponse(CamelModel):
    org_id: str
    name: str
    external_parsing: bool
    settings_version: int
    default_kb_id: UUID
    created_at: datetime

    @classmethod
    def from_model(cls, org: Org) -> "OrgResponse":
        return cls(
            org_id=org.id,
            name=org.name,
            external_parsing=org.external_parsing,
            settings_version=org.settings_version,
            default_kb_id=org.default_kb_id,
            created_at=org.created_at,
        )


class KnowledgeBaseResponse(CamelModel):
    describe_images: bool
    id: UUID
    name: str
    is_default: bool
    embedding_model: str
    embedding_dims: int
    embedding_dimensions_requested: int | None
    file_count: int
    created_at: datetime
    updated_at: datetime

    @classmethod
    def from_model(cls, kb: KnowledgeBase) -> "KnowledgeBaseResponse":
        return cls(
            id=kb.id,
            describe_images=kb.describe_images,
            name=kb.name,
            is_default=kb.is_default,
            embedding_model=kb.embedding_model,
            embedding_dims=kb.embedding_dims,
            embedding_dimensions_requested=kb.embedding_dimensions_requested,
            file_count=kb.file_count,
            created_at=kb.created_at,
            updated_at=kb.updated_at,
        )


def to_json(model: BaseModel) -> dict[str, Any]:
    return model.model_dump(by_alias=True, mode="json")


class FileResponse(CamelModel):
    id: UUID
    kb_id: UUID
    name: str
    version: int
    content_type: str
    size_bytes: int
    sha256: str
    status: str
    error_code: str
    degraded: bool
    created_at: datetime
    updated_at: datetime

    @classmethod
    def from_model(cls, file: KbFile) -> "FileResponse":
        return cls(
            id=file.id,
            kb_id=file.kb_id,
            name=file.name,
            version=file.version,
            content_type=file.content_type,
            size_bytes=file.size_bytes,
            sha256=file.sha256,
            status=file.status.value,
            error_code=file.error_code,
            degraded=file.degraded,
            created_at=file.created_at,
            updated_at=file.updated_at,
        )


class UploadRequest(CamelModel):
    name: str
    size_bytes: StrictInt  # "10" is a client bug, not a size


class UploadTarget(CamelModel):
    url: str
    form_fields: dict[str, str] = Field(alias="fields")  # `fields` would shadow pydantic internals


class UploadTicketResponse(CamelModel):
    file_id: UUID
    upload: UploadTarget
    expires_at: datetime

    @classmethod
    def from_model(cls, ticket: UploadTicket) -> "UploadTicketResponse":
        return cls(
            file_id=ticket.file_id,
            upload=UploadTarget(url=ticket.post.url, fields=ticket.post.fields),
            expires_at=ticket.post.expires_at,
        )


class DownloadUrlResponse(CamelModel):
    url: str
    expires_at: datetime

    @classmethod
    def from_model(cls, link: DownloadLink) -> "DownloadUrlResponse":
        return cls(url=link.url, expires_at=link.expires_at)


class ImportRequest(CamelModel):
    name: DisplayName
    extension: ImportExtension
    source_url: str = Field(repr=False)
    access_token: SecretStr
    source_ref: str
