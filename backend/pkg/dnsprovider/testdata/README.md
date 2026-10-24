# M4-01 offline corpus

This is the only retained, passing M4-01 corpus (13 JSON files). Verify it with
`shasum -a256 -c SHA256SUMS` in this directory. Tests replay the files offline and
create branch variations only in memory.

- `official/`: six **adapted documentation samples**, with source URLs, date and
  explicit adaptations. They are not live successful responses. Domains, native
  IDs, values, comments and request IDs use test data.
- `recordings/`: six **actual read-only authentication rejections** recorded on
  2026-10-24, using built-in obvious FAKE_M401 credentials. No real account data,
  real credentials or DNS mutations. Metadata preserves response origin; no
  request authentication headers are stored.
- `signatures.json`: three independent frozen signing vectors calculated with
  Python's standard library and fake keys; not live signatures.

Negative fixtures assert passing refusal behavior. They are not failed candidate
datasets. Do not overwrite retained recordings or relabel synthetic responses as
live evidence. See the [dataset and reuse record](../../../../docs/validation/M4-01-dataset.md)
for commands and limits; real DNS roundtrips require separately approved scope.
