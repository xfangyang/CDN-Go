#!/bin/sh
# Shared local cache checks; pinned downloads still verify their original SHA256.
sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

cached_binary() {
  [ -x "$1" ] && [ -f "$1.install-stamp" ] &&
    [ "$(cat "$1.install-stamp")" = "$2 $(sha256_file "$1")" ]
}

stamp_binary() {
  printf '%s %s\n' "$2" "$(sha256_file "$1")" > "$1.install-stamp"
}

# Read embedded build information instead of invoking inconsistent version flags.
installed_go_tool() {
  [ -x "$1" ] || return 1
  go version -m "$1" | awk -v want_path="$2" -v want_version="$3" '
    $1 == "path" && $2 == want_path { path_ok = 1 }
    $1 == "mod" && $3 == want_version { version_ok = 1 }
    $1 == "=>" { replaced = 1 }
    END { exit !(path_ok && version_ok && !replaced) }
  '
}
