#!/usr/bin/env bash
set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/../release_bundle.sh"

temporary_directory="$(mktemp -d)"
trap 'rm -rf "$temporary_directory"; cleanup' EXIT

write_release_legal_files "$temporary_directory"

source_commit="$(git -C "$REPOSITORY_ROOT" rev-parse HEAD)"
cmp -s "$REPOSITORY_ROOT/LICENSE" "$temporary_directory/LICENSE"
[[ "$(stat -c '%a' "$temporary_directory/LICENSE")" == "644" ]]
[[ "$(stat -c '%a' "$temporary_directory/SOURCE-CODE.txt")" == "644" ]]
grep -Fxq "License: GPL-3.0" "$temporary_directory/SOURCE-CODE.txt"
grep -Fxq "Source commit: $source_commit" "$temporary_directory/SOURCE-CODE.txt"
grep -Fxq "Source tree: https://github.com/dreamnow31/alexhost31/tree/$source_commit" "$temporary_directory/SOURCE-CODE.txt"

verify_release_legal_files "$temporary_directory"
printf 'GPL-3.0 release notices verified for %s.\n' "$source_commit"
