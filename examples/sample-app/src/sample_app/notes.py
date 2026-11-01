from threading import Lock
from uuid import uuid4

from pydantic import BaseModel, ConfigDict, Field

from sample_app.constants import BODY_MAX_LENGTH, NOTE_MAX_LENGTH, TITLE_MAX_LENGTH


class EchoInput(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True)
    note: str = Field(default="", max_length=NOTE_MAX_LENGTH)


class NoteInput(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True)
    title: str = Field(min_length=1, max_length=TITLE_MAX_LENGTH)
    body: str = Field(default="", max_length=BODY_MAX_LENGTH)


class NoteStore:
    def __init__(self) -> None:
        self._notes: dict[tuple[str, str], dict[str, object]] = {}
        self._lock = Lock()

    def create(self, org: str, key: str, note: NoteInput) -> dict[str, object]:
        with self._lock:
            identity = (org, key)
            if identity not in self._notes:
                note_id = str(uuid4())
                self._notes[identity] = {
                    "id": note_id,
                    "title": note.title,
                    "_thomas": {"modelOutput": f"Created note {note_id}."},
                }
            return self._notes[identity].copy()

    def count(self) -> int:
        with self._lock:
            return len(self._notes)
