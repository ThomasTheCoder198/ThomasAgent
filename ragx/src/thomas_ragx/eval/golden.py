import hashlib
import json
import unicodedata
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Final

CATEGORIES: Final = frozenset({"A1", "A2", "A3", "A4", "A5", "A6"})
LANGS: Final = frozenset({"vi", "en"})
STYLES: Final = frozenset({"clean", "user"})
SUBTYPES: Final = frozenset({"clause", "condition", "table", "multi_clause", "comparison", "figure"})
FORMATS: Final = frozenset({"pdf", "scan", "docx", "xlsx", "pptx", "image", "text"})
ROLES: Final = frozenset({"user", "assistant"})
NORMAL_FORM: Final = "NFC"

FOLLOW_UP: Final = "A3"
NO_EVIDENCE_CATEGORIES: Final = frozenset({"A1", "A4", "A5"})
DOCUMENT_QA: Final = "A2"
FIGURE: Final = "figure"
DEFAULT_STYLE: Final = "clean"
MIN_PAGE: Final = 1
HASH_CHUNK_BYTES: Final = 1 << 20
V2_KEYS: Final = frozenset({"subtype", "style", "format", "history", "expectedAnswer"})


class GoldenError(ValueError):
    """A set line that breaks the schema; the message starts `line N: ` so the owner can find it."""

    def __init__(self, number: int, message: str):
        super().__init__(f"line {number}: {message}")


def normalize(text: str) -> str:
    return " ".join(unicodedata.normalize(NORMAL_FORM, text).lower().split())


@dataclass(frozen=True)
class Turn:
    role: str
    text: str


@dataclass(frozen=True)
class Expected:
    file: str
    quote: str
    page: int | None = None


@dataclass(frozen=True)
class GoldenItem:
    id: str
    lang: str
    category: str
    question: str
    expected: tuple[Expected, ...]
    subtype: str | None = None
    style: str = DEFAULT_STYLE
    format: str | None = None
    history: tuple[Turn, ...] = ()
    expected_answer: str | None = None


def file_sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        while chunk := handle.read(HASH_CHUNK_BYTES):
            digest.update(chunk)
    return digest.hexdigest()


def _choice(number: int, raw: dict[str, Any], key: str, allowed: frozenset[str]) -> str | None:
    value = raw.get(key)
    if key in raw and (not isinstance(value, str) or value not in allowed):
        raise GoldenError(number, f"unknown {key} {value!r}")
    return value


def _text(number: int, raw: dict[str, Any], key: str) -> str:
    value = raw.get(key)
    if not isinstance(value, str):
        raise GoldenError(number, f"{key} must be a string")
    return value


def _turns(number: int, raw: dict[str, Any]) -> tuple[Turn, ...]:
    category = raw["category"]
    history = raw.get("history", [])
    if "history" in raw and category != FOLLOW_UP:
        raise GoldenError(number, f"history is only allowed on {FOLLOW_UP} items, not {category}")
    if not isinstance(history, list):
        raise GoldenError(number, "history must be a list")
    has_v2_evidence = isinstance(raw.get("expected"), list) and any(
        isinstance(entry, dict) and "page" in entry for entry in raw["expected"]
    )
    if category == FOLLOW_UP and not history and (V2_KEYS.intersection(raw) or has_v2_evidence):
        raise GoldenError(number, f"{FOLLOW_UP} items need a non-empty history")
    for turn in history:
        if not isinstance(turn, dict):
            raise GoldenError(number, "history turn must be an object")
        role = _text(number, turn, "role")
        if role not in ROLES:
            raise GoldenError(number, f"history turn has unknown role {role!r}")
        _text(number, turn, "text")
    return tuple(Turn(turn["role"], turn["text"]) for turn in history)


def _evidence(number: int, raw: dict[str, Any], subtype: str | None) -> tuple[Expected, ...]:
    category = raw["category"]
    entries = raw.get("expected")
    if not isinstance(entries, list):
        raise GoldenError(number, "expected must be a list")
    if category in NO_EVIDENCE_CATEGORIES and entries:
        raise GoldenError(number, f"{category} items must have an empty expected")
    if category == DOCUMENT_QA and not entries:
        raise GoldenError(number, f"{DOCUMENT_QA} items need a non-empty expected")
    evidence = []
    for entry in entries:
        if not isinstance(entry, dict):
            raise GoldenError(number, "expected entry must be an object")
        file = _text(number, entry, "file")
        quote = _text(number, entry, "quote")
        page = entry.get("page")
        if "page" in entry and (type(page) is not int or page < MIN_PAGE):
            raise GoldenError(number, f"expected page must be at least {MIN_PAGE}, got {page}")
        if not quote and (subtype != FIGURE or page is None):
            raise GoldenError(number, f"expected quote may be empty only on a {FIGURE} item with a page")
        evidence.append(Expected(file, quote, page))
    return tuple(evidence)


def _item(number: int, raw: dict[str, Any]) -> GoldenItem:
    if not isinstance(raw, dict):
        raise GoldenError(number, "item must be an object")
    category = _text(number, raw, "category")
    lang = _text(number, raw, "lang")
    if category not in CATEGORIES or lang not in LANGS:
        raise GoldenError(number, "unknown category or lang")
    item_id = _text(number, raw, "id")
    question = _text(number, raw, "question")
    if "expectedAnswer" in raw:
        _text(number, raw, "expectedAnswer")
    history = _turns(number, raw)
    subtype = _choice(number, raw, "subtype", SUBTYPES)
    style = _choice(number, raw, "style", STYLES) or DEFAULT_STYLE
    fmt = _choice(number, raw, "format", FORMATS)
    expected = _evidence(number, raw, subtype)
    return GoldenItem(
        id=item_id,
        lang=lang,
        category=category,
        question=question,
        expected=expected,
        subtype=subtype,
        style=style,
        format=fmt,
        history=history,
        expected_answer=raw.get("expectedAnswer"),
    )


def item_from_json(raw: Any, number: int = 0) -> GoldenItem:
    """One item through the schema-v2 rules of a set line; generation drops malformed output with it."""
    return _item(number, raw)


def load_golden(path: Path) -> list[GoldenItem]:
    """JSONL, one item per line (format in tests/eval/README.md); the owner's real set shares it."""
    items: list[GoldenItem] = []
    seen: set[str] = set()
    for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), start=1):
        if not line.strip():
            continue
        try:
            raw = json.loads(line)
        except json.JSONDecodeError as exc:
            raise GoldenError(number, f"invalid JSON: {exc.msg}") from exc
        item = _item(number, raw)
        if item.id in seen:
            raise GoldenError(number, f"duplicate id {item.id!r}")
        seen.add(item.id)
        items.append(item)
    return items
