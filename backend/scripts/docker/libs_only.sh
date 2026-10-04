#!/usr/bin/env bash
# M0-12: only the fixed root build and explicit local development Compose are supported.
printf '%s\n' 'This upstream deployment entry is retired. Use root make build or docker compose --env-file deploy/dev/.env.example -f deploy/dev/compose.yaml up -d for local dependencies.' >&2
exit 1
