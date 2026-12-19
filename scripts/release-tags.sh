#!/usr/bin/env bash
set -euo pipefail

# Restrict SemVer to names directly representable as Docker tags.
num='(0|[1-9][0-9]*)'
identifier="($num|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)"
pattern="^v$num[.]$num[.]$num(-$identifier([.]$identifier)*)?$"
tag=${1:?expected a version tag}
if [[ ! $tag =~ $pattern || $tag == v0.0.* || $tag == v0.1.0-* || ${#tag} -gt 129 ]]; then
    echo "Expected a Docker-compatible SemVer tag starting at v0.1.0" >&2
    exit 1
fi
echo "${tag#v}"
if [[ $tag != *-* ]]; then echo latest; fi
