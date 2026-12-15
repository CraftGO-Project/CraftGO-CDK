#!/usr/bin/env bash
# Tags the next CDK release on origin/main (CraftGO-Docs D82). CDK N.M.P: N = CoreModule API (the /vN of
# the module path), M = new CDK features, P = fixes. None of them needs a new CoreServer unless N goes up.
#   tools/release.sh            show the next patch and minor tags
#   tools/release.sh patch|minor   create that tag and push it (the release workflow makes the GitHub release)
#   tools/release.sh minor --logo  also draw the minor number in the README logo ("CDK 5.5" instead of "CDK 5")
set -euo pipefail
cd "$(dirname "$0")/.."
api=$(sed -n 's/^const API = \([0-9][0-9]*\).*/\1/p' coremodule/coremodule.go)
grep -q "^module github.com/CraftGO-Project/CraftGO-CDK/v$api\$" go.mod || { echo "go.mod module line must end in /v$api (API $api)"; exit 1; }
git fetch -q --tags origin main
last=$(git tag -l "v$api.*" --sort=-v:refname | head -1)
if [ -z "$last" ]; then patch="v$api.0.0"; minor="v$api.0.0"; else
  IFS=. read -r _ m p <<<"${last#v}"
  patch="v$api.$m.$((p + 1))"; minor="v$api.$((m + 1)).0"
fi
echo "CDK $api: last ${last:-none}; next patch $patch, next minor $minor (origin/main $(git rev-parse --short origin/main))"
case "${1:-}" in
  patch) next=$patch ;; minor) next=$minor ;; "") exit 0 ;; *) echo "usage: tools/release.sh [patch|minor]"; exit 1 ;;
esac
msg="CDK $next (CoreModule API $api)"
if [ "${2:-}" = --logo ]; then v=${next#v}; msg="$msg

logo: ${v%.*}"; fi
git tag -a "$next" -m "$msg" origin/main
git push origin "$next"
echo "Modules: go get github.com/CraftGO-Project/CraftGO-CDK/v$api@$next"
