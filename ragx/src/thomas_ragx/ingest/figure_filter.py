from dataclasses import dataclass


@dataclass(frozen=True)
class FigureInfo:
    width_px: int
    height_px: int
    area_ratio: float
    sha256: str


def should_describe(figure: FigureInfo, seen: set[str], *, min_side_px: int, min_area_ratio: float) -> bool:
    if (
        min(figure.width_px, figure.height_px) < min_side_px
        or figure.area_ratio < min_area_ratio
        or figure.sha256 in seen
    ):
        return False
    seen.add(figure.sha256)
    return True
