#!/usr/bin/env bash
# 发版的三个步骤，由 release.yml 依次调用，流程说明见 docs/runner.md。
#   release.sh prepare  生成升版提交并存成 release.bundle，不推送
#   release.sh publish  推送已通过测试的升版提交和标签，发布 Release，可以重跑
#   release.sh cleanup  只保留最近几个正式版本
# 环境变量：GH_TOKEN、GITHUB_REPOSITORY、GITHUB_SHA；prepare 可选 VERSION、EXPECT_SHA，publish 和 cleanup 必填 VERSION，publish 另需 CANDIDATE
set -euo pipefail
cd "$(dirname "$0")/.."
source ./git_tag.sh
keep=2 # 保留最近几个正式版本
bundle='release.bundle'
candidate_ref='refs/heads/release-candidate'

remote_ref() {
    local refs
    refs=$(release_retry release_read git ls-remote --refs "$remote" "$1") || return 1
    cut -f1 <<< "$refs"
}

highest_tag() {
    local refs
    refs=$(release_retry release_read git ls-remote --refs "$remote" 'refs/tags/v*') || return 1
    awk '$2~/^refs\/tags\/v[0-9]+\.[0-9]+\.[0-9]+$/ {print substr($2,11)}' <<< "$refs" | sort -V | tail -1
}

published_versions() {
    local releases
    releases=$(release_retry release_read gh release list --repo "$GITHUB_REPOSITORY" --limit 100 \
        --exclude-drafts --exclude-pre-releases --json tagName --jq '.[].tagName') || return 1
    awk '/^v[0-9]+\.[0-9]+\.[0-9]+$/' <<< "$releases" | sort -rV
}

next_version() {
    local major minor patch
    IFS=. read -r major minor patch <<< "${1#v}"
    patch=$((patch + 1))
    if (( patch == 1000 )); then patch=0; minor=$((minor + 1)); fi
    if (( minor == 1000 )); then minor=0; major=$((major + 1)); fi
    echo "v$major.$minor.$patch"
}

release_prepare() {
    local base published previous highest version log updated message sha
    base=$(git rev-parse HEAD)
    [[ -z ${EXPECT_SHA:-} || $EXPECT_SHA == "$base" ]] ||
        { echo "$branch 在触发后有新提交，请同步后重新发版" >&2; exit 1; }

    # changelog 从最近一次成功的 Release 算起，没有发布成功的标签不算
    published=$(published_versions)
    published=$(head -1 <<< "$published")
    previous=''
    if [[ -n $published ]]; then
        previous=$(remote_ref "refs/tags/$published")
        [[ -n $previous ]] || { echo "$published 有 Release 但没有标签，请先核对" >&2; exit 1; }
        git merge-base --is-ancestor "$previous" "$base" || { echo "$published 不在 $branch 的历史里" >&2; exit 1; }
    fi
    highest=$(highest_tag)
    version=${VERSION:-$(next_version "${highest:-$(release_version < "$config")}")}
    release_newer "${highest:-v0.0.0}" "$version" || { echo "版本必须高于 $highest" >&2; exit 1; }
    log="changelog/$version.md"
    [[ ! -e $log ]] || { echo "$log 已存在，请先核对" >&2; exit 1; }

    updated=$(release_version "$version" < "$config")
    printf '%s\n' "$updated" > "$config"
    mkdir -p changelog
    {
        printf '## %s ChangeLog\n\n' "$version"
        git log --reverse --format='- %as %h %s' "${previous:+$previous..}$base" |
            while IFS= read -r entry; do
                release_marker "${entry#- * * }" || printf '%s\n' "$entry"
            done
    } > "$log"
    message="Prepare release ${version}_$(date -u +%Y-%m-%d_%H:%M:%S)_UTC"
    release_marker "$message" "$version"
    git add -- "$config" "$log"
    git -c user.name="$GITHUB_ACTOR" -c user.email="$GITHUB_ACTOR_ID+$GITHUB_ACTOR@users.noreply.github.com" \
        commit --quiet -m "$message" -- "$config" "$log"
    sha=$(git rev-parse HEAD)
    release_verify "$base" "$sha" "$version"
    git update-ref "$candidate_ref" "$sha"
    git bundle create "$bundle" "$base..$candidate_ref"
    printf 'version=%s\nsha=%s\n' "$version" "$sha" >> "$GITHUB_OUTPUT"
    echo "$version 的升版提交 $sha 已生成，尚未推送"
}

# release_verify 起点 升版提交 版本：升版提交只能在起点上改版本号和这一版的 changelog
release_verify() {
    local base=$1 sha=$2 version=$3 files
    files=$(git diff --name-only "$base" "$sha" | sort)
    [[ $(git rev-parse "$sha^@") == "$base" &&
       $files == "$(printf '%s\n' "$config" "changelog/$version.md" | sort)" &&
       $(git diff --numstat "$base" "$sha" -- "$config" | cut -f1,2) == $'1\t1' &&
       $(git show "$sha:$config" | release_version) == "$version" ]] &&
        release_marker "$(git log -1 --format=%s "$sha")" "$version" ||
        { echo "$sha 不是 $version 的升版提交" >&2; return 1; }
}

release_publish() {
    local version=$VERSION sha=$CANDIDATE base=$GITHUB_SHA tag head highest previous delay
    git fetch --quiet --no-tags "$bundle" "$candidate_ref"
    [[ $(git rev-parse FETCH_HEAD) == "$sha" ]] || { echo "$bundle 与通过测试的提交不一致" >&2; exit 1; }
    release_verify "$base" "$sha" "$version"

    # 升版提交和标签要么一起写入，要么都不写入。推送结果不明时先核对远端再重试
    for delay in 0 3 10 20; do
        sleep "$delay"
        tag=$(remote_ref "refs/tags/$version")
        [[ $tag != "$sha" ]] || break
        [[ -z $tag ]] || { echo "$version 已指向其他提交 $tag" >&2; exit 1; }
        head=$(remote_ref "refs/heads/$branch")
        [[ $head == "$base" ]] || { echo "测试期间 $branch 有新提交，没有写入任何内容，请重新发版" >&2; exit 1; }
        highest=$(highest_tag)
        release_newer "${highest:-v0.0.0}" "$version" || { echo "已有更新的版本 $highest" >&2; exit 1; }
        git push --atomic --no-follow-tags "$remote" "$sha:refs/heads/$branch" "$sha:refs/tags/$version" || true
    done
    [[ $(remote_ref "refs/tags/$version") == "$sha" ]] || { echo "升版提交没有推送成功，请重跑失败的任务" >&2; exit 1; }

    highest=$(highest_tag)
    [[ $highest == "$version" ]] || { echo "已有更新的版本 $highest" >&2; exit 1; }
    if ! gh release view "$version" --repo "$GITHUB_REPOSITORY" >/dev/null 2>&1; then
        git show "$sha:changelog/$version.md" > release_notes.md
        release_retry gh release create "$version" --repo "$GITHUB_REPOSITORY" --verify-tag --latest \
            --title "$version" --notes-file release_notes.md
    fi
    previous=$(remote_ref refs/tags/latest)
    if [[ $previous != "$sha" ]]; then
        release_retry git push --no-follow-tags --force-with-lease="refs/tags/latest:$previous" "$remote" "$sha:refs/tags/latest"
    fi
    echo "$version 已发布，latest 指向 $sha"
}

release_cleanup() {
    local releases old
    releases=$(published_versions)
    [[ $(head -1 <<< "$releases") == "$VERSION" ]] || { echo "最新版本不是 ${VERSION}，不清理" >&2; exit 1; }
    while read -r old; do
        [[ -n $old ]] || continue
        gh release delete "$old" --repo "$GITHUB_REPOSITORY" --yes --cleanup-tag
        echo "已删除旧版本 $old"
    done <<< "$(tail -n +$((keep + 1)) <<< "$releases")"
}

case "${1:-}" in
    prepare|publish|cleanup) "release_$1" ;;
    *) echo 'Usage: release.sh prepare|publish|cleanup' >&2; exit 2 ;;
esac
