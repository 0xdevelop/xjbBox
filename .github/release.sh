#!/usr/bin/env bash
# 发布已通过测试的升版提交。每一步都可以重跑：已完成的会核对后跳过。
set -euo pipefail
cd "$(dirname "$0")/.."
source ./git_tag.sh
keep=2 # 保留最近几个正式版本

sha=$(git rev-parse HEAD)
version=$(release_version < "$config")
release_marker "$(git log -1 --format=%s)" "$version" || { echo "不是 $version 的升版提交" >&2; exit 1; }

remote_ref() {
    local refs
    refs=$(release_retry release_read git ls-remote --refs "$remote" "$1") || return 1
    cut -f1 <<< "$refs"
}

release_publish() {
    local tag highest previous
    tag=$(remote_ref "refs/tags/$version")
    [[ -z $tag || $tag == "$sha" ]] || { echo "$version 已指向其他提交 $tag" >&2; exit 1; }
    highest=$(git ls-remote --refs "$remote" 'refs/tags/v*' |
        awk '$2~/^refs\/tags\/v[0-9]+\.[0-9]+\.[0-9]+$/ {print substr($2,11)}' | sort -V | tail -1)
    [[ -z $highest || $highest == "$version" ]] || release_newer "$highest" "$version" ||
        { echo "已有更新的版本 $highest" >&2; exit 1; }

    if [[ -z $tag ]]; then
        release_retry git push --no-follow-tags "$remote" "$sha:refs/tags/$version"
    fi
    if ! gh release view "$version" --repo "$GITHUB_REPOSITORY" >/dev/null 2>&1; then
        release_retry gh release create "$version" --repo "$GITHUB_REPOSITORY" --verify-tag --latest \
            --title "$version" --notes-file "changelog/$version.md"
    fi
    previous=$(remote_ref refs/tags/latest)
    if [[ $previous != "$sha" ]]; then
        release_retry git push --no-follow-tags --force-with-lease="refs/tags/latest:$previous" "$remote" "$sha:refs/tags/latest"
    fi
    echo "$version 已发布，latest 指向 $sha"
}

release_cleanup() {
    local releases old
    releases=$(release_retry release_read gh release list --repo "$GITHUB_REPOSITORY" --limit 100 \
        --exclude-drafts --exclude-pre-releases --json tagName --jq '.[].tagName')
    releases=$(grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' <<< "$releases" | sort -rV)
    [[ $(head -1 <<< "$releases") == "$version" ]] || { echo "最新版本不是 ${version}，不清理" >&2; exit 1; }
    while read -r old; do
        [[ -n $old ]] || continue
        gh release delete "$old" --repo "$GITHUB_REPOSITORY" --yes --cleanup-tag
        echo "已删除旧版本 $old"
    done <<< "$(tail -n +$((keep + 1)) <<< "$releases")"
}

case "${1:-}" in
    publish|cleanup) "release_$1" ;;
    *) echo 'Usage: release.sh publish|cleanup' >&2; exit 2 ;;
esac
