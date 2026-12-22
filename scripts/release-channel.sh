#!/usr/bin/env bash
set -euo pipefail

# Both GitHub and the container registry use this decision. Fail before
# building if the tag cannot represent a version in both destinations.
export LC_ALL=C
tag=${1:-}
number='(0|[1-9][0-9]*)'
version="v$number\.$number\.$number"
identifier="($number|[0-9]*[A-Za-z-][0-9A-Za-z-]*)"
if (( ${#tag} <= 128 )) && [[ $tag =~ ^$version$ ]]; then
  echo 'stable=true'
elif (( ${#tag} <= 128 )) && [[ $tag =~ ^$version-$identifier(\.$identifier)*$ ]]; then
  echo 'stable=false'
else
  echo '需要 v主版本.次版本.修订号 格式，可附加预发布后缀。' >&2
  exit 1
fi
