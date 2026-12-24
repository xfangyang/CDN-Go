#!/bin/sh
# M0-08: verify the actual Linux delivery binaries, including on a Darwin host.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_dir"
verify_host_os=$(go env GOHOSTOS)
verify_host_arch=$(go env GOHOSTARCH)
GOOS="$verify_host_os" GOARCH="$verify_host_arch" go -C backend run ./tools/check-binary "$repo_dir/dist/cdn-master" "$repo_dir/dist/cdn-license" "$repo_dir/dist/cdn-agent" "$repo_dir/dist/cdn-monitor"
for service in cdn-master cdn-license cdn-agent cdn-monitor; do
  # Reuse the existing PostgreSQL test image only as an isolated Linux runtime;
  # no database, network, writable host directory or application service starts.
  reported=$(docker run --rm --platform linux/amd64 --network none --read-only \
    --cap-drop ALL --security-opt no-new-privileges --user 65534:65534 \
    --mount "type=bind,src=$repo_dir/dist,dst=/delivery,readonly" \
    --entrypoint "/delivery/$service" postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24 --version)
  # Section 15.7: a release build must report exactly the version it was built as.
  if [ -n "${VERSION:-}" ] && [ "$reported" != "$VERSION" ]; then
    printf '%s reports version %s, expected %s\n' "$service" "$reported" "$VERSION" >&2; exit 1
  fi
  printf '%s: isolated Linux startup passed.\n' "$service"
done
# R-LIC-10: test both the actual production flags and the explicit local development exception.
go -C backend test -tags=production ./pkg/licenseclient -run TestM206Production -count=1
go -C backend test -tags=development,production ./pkg/licenseclient -run TestM206Production -count=1
go -C backend test -tags=development ./pkg/licenseclient -run TestM206Development -count=1
# R-SEC-01: the communication HTTP exception never applies to a production build.
go -C backend test -tags=production ./app/admin/service/internal/server -run TestM208Production -count=1
go -C backend test -tags=development,production ./app/admin/service/internal/server -run TestM208Production -count=1
go -C backend test -tags=development ./app/admin/service/internal/server -run TestM208Development -count=1
go -C agent test -tags=production ./internal/client -run TestM302Production -count=1
go -C agent test -tags=development,production ./internal/client -run TestM302Production -count=1
go -C agent test -tags=development ./internal/client -run TestM302Development -count=1
