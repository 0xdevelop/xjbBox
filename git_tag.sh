#!/usr/bin/env bash
# 发版：检查本地代码后触发 Actions 的 Release，不改文件也不提交。流程说明见 docs/runner.md。
# 用法：./git_tag.sh 或 ./git_tag.sh custom vX.Y.Z。被 source 时只提供函数。
set -euo pipefail
branch='main'
config='config/config.go'
key='ProjectVersion'
remote='origin'

release_retry() {
    local delay
    for delay in 0 3 10 20; do
        if (( delay )); then sleep "$delay"; fi
        if "$@"; then return 0; fi
    done
    return 1
}

release_read() {
    local result
    result=$("$@") || return 1
    printf '%s\n' "$result"
}

release_version() {
    awk -v key="$key" -v nextver="${1:-}" '
        key == "" || $0 ~ ("^[[:space:]]*((const|var)[[:space:]]+)?\"?" key "\"?[[:space:]]*[:=][[:space:]]*\"") {
            value = $0
            if (key != "") sub(/^[^:=]*[:=][[:space:]]*"/, "", value)
            sub(/".*$/, "", value)
            if (++count != 1 || value !~ /^v?(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)$/) exit 1
            prefix = sub(/^v/, "", value) ? "v" : ""
            if (!nextver) print "v" value
            else sub(/v?[0-9]+[.][0-9]+[.][0-9]+/, prefix substr(nextver,2))
        }
        nextver { print }
        END { if (count != 1) exit 1 }
    '
}

release_newer() {
    [[ $2 =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ && $1 != "$2" &&
       $(printf '%s\n' "$1" "$2" | sort -V | tail -1) == "$2" ]]
}

release_marker() {
    [[ $1 =~ ^(Release:--:|Prepare\ release)\ (v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*))_[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{2}:[0-9]{2}:[0-9]{2}_UTC$ ]] || return 1
    [[ -z ${2:-} || ${BASH_REMATCH[2]} == "$2" ]] || return 1
}

[[ ${BASH_SOURCE[0]} == "$0" ]] || return 0
cd "$(dirname "$0")"
case "${1:-auto}:$#" in
    auto:0|auto:1) next='' ;;
    custom:1|custom:2)
        next=${2:-}
        [[ -n $next ]] || read -r -p "当前 $(release_version < "$config")，新版本号 " next
        next="v${next#v}"
        release_newer v0.0.0 "$next" || { echo "版本号格式应为 vX.Y.Z" >&2; exit 2; } ;;
    *) echo 'Usage: ./git_tag.sh [auto|custom [vX.Y.Z]]' >&2; exit 2 ;;
esac
[[ $(git branch --show-current) == "$branch" && -z $(git status --porcelain) ]] ||
    { echo "请在干净的 $branch 上发版" >&2; exit 1; }
release_retry git fetch --no-tags "$remote" "refs/heads/$branch"
sha=$(git rev-parse HEAD)
[[ $sha == "$(git rev-parse FETCH_HEAD)" ]] || { echo "请先同步 $remote/$branch" >&2; exit 1; }
repo=$(git remote get-url "$remote" | sed -E 's#^.*[:/]([^/:]+/[^/]+)$#\1#; s#\.git$##')
access=$(release_retry release_read gh api "repos/$repo" --jq '"\(.fork) \(.permissions.push)"') ||
    { echo "读不到 $repo，请先执行 gh auth login" >&2; exit 1; }
[[ $access == 'false true' ]] || { echo "$repo 是 fork，或当前账号没有写权限，不能发版" >&2; exit 1; }
go vet ./...
go test ./...
gh workflow run release.yml --repo "$repo" --ref "$branch" -f "version=$next" -f "sha=$sha"
echo "已触发发版，进度见 https://github.com/$repo/actions/workflows/release.yml"
