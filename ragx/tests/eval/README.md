# Synthetic evaluation corpus

## Purpose

This committed fictional corpus is used by CI and the S6 Vietnamese BM25 tokenizer spike. It contains five source files and 34 questions. The owner's real evaluation set lives under git-ignored `docs/` and uses the same format (O4).

## Entry points

- `synthetic.jsonl` and the colocated source files: offline fictional retrieval/evaluation fixtures.

## Conventions

Each line of `synthetic.jsonl` is a UTF-8 JSON object with `id`, `lang` (`vi` or `en`), `category`, `question`, and `expected` fields. Schema v2 adds optional `subtype`, `style`, `format`, `history`, `expectedAnswer` and `expected[].page`; a v1 line like these loads unchanged (loader rules: the eval module README). `expected` is a list of `{ "file": ..., "quote": ... }` objects. Empty `expected` lists are excluded from recall and MRR.

Categories A1–A6 cover greeting and identity (A1), factual retrieval (A2), follow-up question with prior `history` (A3, schema v2; the earlier "document summary" meaning is retired), out-of-scope questions (A4), unsupported answers (A5), and comparison across evidence (A6). This set includes A1, A2, A4, A5, and A6; it has no A3 item. New A3 items need `history`; legacy v1 A3 lines without v2 keys still load. The set does not claim full category coverage.

Expected quotes are matched against their source after NFC normalization, lowercasing, and whitespace collapsing. The corpus consistency test enforces this relationship.

The eval harness (`ragx eval run`, [README](../../src/thomas_ragx/eval/README.md)) reads this format and defines the metrics.

## Dependencies

- Uses: the evaluation golden-set loader and source text normalization rules.
- Used by: ragx evaluation, tokenizer and corpus-consistency tests.

## Run & test

```bash
cd ragx
uv run pytest -q tests/unit/test_eval_corpus.py tests/unit/test_golden_v2.py tests/unit/test_eval_report.py
```
