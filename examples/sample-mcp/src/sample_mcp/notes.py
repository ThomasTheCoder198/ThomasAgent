from dataclasses import dataclass, field
from typing import TypedDict
from uuid import uuid4


class Note(TypedDict):
    id: str
    title: str


@dataclass
class Notes:
    """A store per app instance; restarting the example intentionally discards all notes."""

    _items: dict[str, Note] = field(default_factory=dict)

    def add(self, title: str) -> Note:
        note = Note(id=str(uuid4()), title=title)
        self._items[note["id"]] = note
        return note

    def search(self, query: str) -> list[Note]:
        return [note for note in self.all() if query.casefold() in note["title"].casefold()]

    def all(self) -> list[Note]:
        return list(self._items.values())

    def delete(self, note_id: str) -> bool:
        return self._items.pop(note_id, None) is not None

    def __len__(self) -> int:
        return len(self._items)
