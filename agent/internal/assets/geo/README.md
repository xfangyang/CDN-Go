# ip2region IPv4 region database

- Source: <https://github.com/lionsoul2014/ip2region>, commit `cbedc5162f6f6731ce94ce9b11af3205f5ccbe0d` (2026-12-17), file `data/ip2region_v4.xdb`.
- Licence: Apache-2.0 or MIT, at the user's choice (copy in `LICENSE.ip2region.md`).
- `ip2region_v4.xdb.gz` is that file compressed with `gzip -9 -n`; SHA-256 of the file itself:
  `b2a4513fb7f0a2fb4c7e17f47cb6628f5c7bf9a701678ebd49d09636ec861996`.
- To update: download the new file, compress it the same way, change `GeoSHA256` in `../geo.go` and this note.
