#!/usr/bin/env bash
# 升版：更新版本号和 changelog，推送升版提交。正式标签和 Release 由 Actions 在全部平台测试通过后发布。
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
[[ $(git branch --show-current) == "$branch" && -z $(git status --porcelain) ]] ||
    { echo "请在干净的 $branch 上发版" >&2; exit 1; }
release_retry git fetch --no-tags "$remote" "refs/heads/$branch"
[[ $(git rev-parse HEAD) == "$(git rev-parse FETCH_HEAD)" ]] ||
    { echo "请先同步 $remote/${branch}，再单独推送升版提交" >&2; exit 1; }

current=$(release_version < "$config")
IFS=. read -r major minor patch <<< "${current#v}"
case "${1:-auto}:$#" in
    auto:0|auto:1)
        patch=$((patch + 1))
        if (( patch == 1000 )); then patch=0; minor=$((minor + 1)); fi
        if (( minor == 1000 )); then minor=0; major=$((major + 1)); fi
        next="v$major.$minor.$patch" ;;
    custom:1|custom:2)
        next=${2:-}
        [[ -n $next ]] || read -r -p "当前 ${current}，新版本号 " next
        next="v${next#v}" ;;
    *) echo 'Usage: ./git_tag.sh [auto|custom [vX.Y.Z]]' >&2; exit 2 ;;
esac
release_newer "$current" "$next" || { echo "版本必须高于 $current" >&2; exit 1; }
refs=$(release_retry release_read git ls-remote --refs "$remote" refs/tags/latest 'refs/tags/v*')
previous=$(awk '$2=="refs/tags/latest" {print $1}' <<< "$refs")
highest=$(awk '$2~/^refs\/tags\/v[0-9]+\.[0-9]+\.[0-9]+$/ {print substr($2,11)}' <<< "$refs" | sort -V | tail -1)
if [[ -n $highest ]]; then
    release_newer "$highest" "$next"
    [[ -n $previous && $(awk -v tag="refs/tags/$highest" '$2==tag {print $1}' <<< "$refs") == "$previous" ]] ||
        { echo "请先核对 $highest 与 latest" >&2; exit 1; }
    git merge-base --is-ancestor "$previous" HEAD
else
    [[ -z $previous ]] || exit 1
fi
log="changelog/$next.md"
[[ ! -e $log ]] && ! git show-ref --verify --quiet "refs/tags/$next" || exit 1
updated=$(release_version "$next" < "$config")
printf '%s\n' "$updated" > "$config"
[[ $(release_version < "$config") == "$next" ]] || exit 1
message="Prepare release ${next}_$(date -u +%Y-%m-%d_%H:%M:%S)_UTC"
release_marker "$message" "$next" || { echo "升版标题不合格 $message" >&2; exit 1; }
mkdir -p changelog
{
    printf '## %s ChangeLog\n\n' "$next"
    git log --reverse --format='- %as %h %s' "${previous:+$previous..}HEAD" |
        while IFS= read -r entry; do
            release_marker "${entry#- * * }" || printf '%s\n' "$entry"
        done
} > "$log"
go vet ./...
go test ./...
git diff --cached --quiet
git add -- "$config" "$log"
git diff --exit-code --stat
git commit -m "$message" -- "$config" "$log"
sha=$(git rev-parse HEAD)
release_retry git push --no-follow-tags "$remote" "$sha:refs/heads/$branch" ||
    { echo "核对远端后重推同一提交 ${sha}，勿重复升版" >&2; exit 1; }
echo "$next 已提交到 ${branch}，请在 Actions 查看 Release"
