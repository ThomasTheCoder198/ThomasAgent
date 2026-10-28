import json
import os
import tempfile
from collections import Counter
from collections.abc import Callable, Mapping, Sequence
from pathlib import Path
from typing import Any, Final

from thomas_ragx.eval.golden import FIGURE, GoldenError, GoldenItem, file_sha256, load_golden

# Spec §5 target mix; the freeze only needs every category present, the shares steer generation quotas.
TARGET_MIX: Final[Mapping[str, float]] = {
    "A1": 0.08,
    "A2": 0.45,
    "A3": 0.15,
    "A4": 0.08,
    "A5": 0.12,
    "A6": 0.12,
}
# Equal to `eval_min_slice_items`, so the `subtype:figure` slice is always large enough for the slice gate.
FIGURE_ITEMS_MIN: Final = 10
SAMPLE_COLUMNS: Final = ("id", "category", "question", "expected answer", "quote", "page", "verifier note")
CELL_SEPARATOR: Final = " | "
ENTRY_SEPARATOR: Final = "; "
MISSING_CELL: Final = ""


class GoldenFrozenError(GoldenError):
    """A freeze or frozen-check refusal; not tied to one set line, so no `line N:` prefix."""

    def __init__(self, message: str):
        ValueError.__init__(self, message)


def write_text_atomic(path: Path, text: str) -> None:
    """UTF-8, LF, temp file in the same directory then rename, so a crash never leaves half a file."""
    descriptor, temp = tempfile.mkstemp(dir=path.parent, prefix=f".{path.name}.part-")
    try:
        with os.fdopen(descriptor, "wb") as handle:
            handle.write(text.encode("utf-8"))
        Path(temp).replace(path)
    finally:
        Path(temp).unlink(missing_ok=True)


def _write_json(path: Path, record: Mapping[str, Any]) -> None:
    write_text_atomic(path, json.dumps(record, ensure_ascii=False, indent=1) + "\n")


def freeze(
    set_path: Path, manifest_path: Path, out: Path, *, now: Callable[[], str], owner_reviewed: bool
) -> None:
    """One freeze for all of M6 (index R15): refuses anything the gate would later have to trust blindly."""
    if not owner_reviewed:
        raise GoldenFrozenError("freeze needs the owner's sample review (--owner-reviewed)")
    if out.exists():
        raise GoldenFrozenError(f"{out.name} is already frozen; M6 permits one freeze")
    items = load_golden(set_path)  # a loader error is a refusal, with its line number
    by_category = Counter(item.category for item in items)
    missing = sorted(category for category in TARGET_MIX if by_category[category] == 0)
    if missing:
        raise GoldenFrozenError(f"set has no item of categories {missing}")
    figures = sum(item.subtype == FIGURE for item in items)
    if figures < FIGURE_ITEMS_MIN:
        raise GoldenFrozenError(f"set has {figures} figure items, at least {FIGURE_ITEMS_MIN} are required")
    _write_json(
        out,
        {
            "setSha256": file_sha256(set_path),
            "manifestSha256": file_sha256(manifest_path),
            "frozenAt": now(),
            "items": len(items),
            "byCategory": dict(sorted(by_category.items())),
        },
    )


def check_frozen(set_path: Path, manifest_path: Path, frozen_path: Path) -> None:
    try:
        record = json.loads(frozen_path.read_text(encoding="utf-8"))
        expected_set, expected_manifest = record["setSha256"], record["manifestSha256"]
    except FileNotFoundError:
        raise GoldenFrozenError(f"{frozen_path.name} not found: the set is not frozen") from None
    except (ValueError, KeyError, TypeError):
        raise GoldenFrozenError(f"{frozen_path.name} is not a freeze record") from None
    for path, expected in ((set_path, expected_set), (manifest_path, expected_manifest)):
        if file_sha256(path) != expected:
            raise GoldenFrozenError(f"{path.name} changed since {frozen_path.name} was written")


def _cell(text: str) -> str:
    return " ".join(text.replace("|", "\\|").split())


def sample_table(items: Sequence[GoldenItem], notes: Mapping[str, str]) -> str:
    """Markdown table for the owner review; every cell is escaped so a quote cannot break a row."""
    rows = [
        (
            item.id,
            item.category,
            item.question,
            item.expected_answer or MISSING_CELL,
            ENTRY_SEPARATOR.join(entry.quote for entry in item.expected if entry.quote),
            ENTRY_SEPARATOR.join(str(entry.page) for entry in item.expected if entry.page is not None),
            notes.get(item.id, MISSING_CELL),
        )
        for item in items
    ]
    lines = [
        f"| {CELL_SEPARATOR.join(SAMPLE_COLUMNS)} |",
        f"| {CELL_SEPARATOR.join('---' for _ in SAMPLE_COLUMNS)} |",
    ]
    lines.extend(f"| {CELL_SEPARATOR.join(_cell(cell) for cell in row)} |" for row in rows)
    return "\n".join(lines)
