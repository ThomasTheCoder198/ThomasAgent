# Eval util

## Purpose

`ReadMeasures` accepts only a complete retrieval report of the same frozen set before copying its measures block.
File helpers of `core eval`: atomic writes, the set, freeze, manifest and measures readers, `--toggles`, `--ids` (`ParseIDs`, `SelectItems`), the setup state file, the candidate export file.

## Entry points
- `files.go` (`WriteFileAtomic`, `ReadSet`, `SnapshotStore`), `inputs.go` (`ParseToggles`, `ParseIDs`, `SelectItems`, `ReadMeasures`, `ReadManifest`), `sweep_inputs.go` (`ParseThresholds`: a required list of probabilities with no default; `ReadPairs` and `WritePairsAtomic`: the local JSONL `{claim, evidence}` pairs of the citation sweep), `candidates.go` (`EncodeJSONL`: one compact LF line per export line, no HTML escaping, no BOM)

## Dependencies
- Uses: `eval/model`, standard library
- Used by: `cmd/core`, `eval/service` tests

## Run & test
```bash
cd backend-core
go test ./internal/eval/util -count=1
```

## Conventions
See `../README.md` and AGENTS.md rules 13 and 14.
