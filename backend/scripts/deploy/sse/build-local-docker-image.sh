#!/usr/bin/env bash
# M0-12: upstream deployment is outside the native CDN-Go delivery contract.
printf '%s\n' 'This upstream deployment entry is retired. Use root make build; native installation is implemented in M9.' >&2
exit 1
