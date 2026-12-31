#!/usr/bin/env bash
# 发版的三个步骤，由 release.yml 依次调用，流程说明见 docs/runner.md。
#   release.sh prepare  确认 main 的测试结果，生成升版提交并存成 release.bundle，不推送
#   release.sh publish  推送升版提交和标签，公开 Release，可以重跑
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

published_versions() {
    local releases
    releases=$(release_retry release_read gh release list --repo "$GITHUB_REPOSITORY" --limit 100 \
        --exclude-drafts --exclude-pre-releases --json tagName --jq '.[].tagName') || return 1
    awk '/^v[0-9]+\.[0-9]+\.[0-9]+$/' <<< "$releases" | sort -rV
}

# 输出某个提交在 main 上的测试结果：passed、failed、running，没有跑过为 none
test_state() {
    local run id status result failed
    run=$(release_retry release_read gh api \
        "repos/$GITHUB_REPOSITORY/actions/workflows/test.yml/runs?head_sha=$1&event=push&branch=$branch&per_page=1" \
        --jq '.workflow_runs[] | [.id, .status, (.conclusion // "none")] | @tsv') || return 1
    [[ -n $run ]] || { echo none; return; }
    IFS=$'\t' read -r id status result <<< "$run"
    if [[ $status != completed ]]; then echo running; return; fi
    case "$result" in
        success) echo passed; return ;;
        skipped) echo none; return ;;
    esac
    # 没有执行过任何步骤的是没排到 runner，requeue.yml 会重跑，继续等
    failed=$(release_retry release_read gh api "repos/$GITHUB_REPOSITORY/actions/runs/$id/jobs?per_page=100" \
        --jq '[.jobs[] | select(.conclusion != "success" and .conclusion != "skipped" and (.steps | length) > 0)] | length') || return 1
    if [[ $failed == 0 ]]; then echo running; else echo failed; fi
}

# main 上已通过的提交不重复测试；正在测试的等它结束；没有测试过的输出 false，由 Testing 任务现测
release_tested() {
    local state waited
    for (( waited = 0; waited < 180; waited++ )); do
        state=$(test_state "$1") || { echo "读不到 $branch 的测试结果" >&2; return 1; }
        case "$state" in
            passed) echo true; return ;;
            none) echo false; return ;;
            failed) echo "$branch 上的测试没有通过，没有写入任何内容，请修好后再发版" >&2; return 1 ;;
        esac
        sleep 20
    done
    echo "等了 1 小时，$branch 上的测试还没有结束，没有写入任何内容，请稍后重新发版" >&2
    return 1
}

release_prepare() {
    local base published previous highest version log updated message sha tested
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
        [[ $previous != "$base" ]] || { echo "$published 之后没有新提交，不需要发版" >&2; exit 1; }
    fi
    highest=$(highest_tag)
    version=${VERSION:-$(next_version "${highest:-$(release_version < "$config")}")}
    release_newer "${highest:-v0.0.0}" "$version" || { echo "版本必须高于 $highest" >&2; exit 1; }
    log="changelog/$version.md"
    [[ ! -e $log ]] || { echo "$log 已存在，请先核对" >&2; exit 1; }

    tested=$(release_tested "$base") || exit 1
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
    printf 'version=%s\nsha=%s\ntested=%s\n' "$version" "$sha" "$tested" >> "$GITHUB_OUTPUT"
    { cat "$log"; echo; [[ $tested == true ]] && echo "$branch 上的测试已通过，直接发布。" || echo "$branch 上没有测试记录，先测试再发布。"; } >> "$GITHUB_STEP_SUMMARY"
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

# 输出 VERSION 对应 Release 的状态：true 草稿，false 已公开，没有则为空
draft_state() {
    release_retry release_read gh release list --repo "$GITHUB_REPOSITORY" --limit 100 --json tagName,isDraft \
        --jq ".[] | select(.tagName == \"$VERSION\") | .isDraft"
}

# 公开前先建好草稿，写入 main 之后只剩公开这一步
release_draft() {
    local state
    git show "$CANDIDATE:changelog/$VERSION.md" > release_notes.md
    state=$(draft_state)
    case "$state" in
        '') release_retry gh release create "$VERSION" --repo "$GITHUB_REPOSITORY" --draft --target "$branch" \
            --title "$VERSION" --notes-file release_notes.md ;;
        true) release_retry gh release edit "$VERSION" --repo "$GITHUB_REPOSITORY" --notes-file release_notes.md ;;
    esac
}

# release_abort 原因：没有写入 main 时停下，并删掉这次的草稿
release_abort() {
    if [[ $(draft_state) == true ]]; then
        gh release delete "$VERSION" --repo "$GITHUB_REPOSITORY" --yes || echo "草稿 $VERSION 没有删掉，不影响下次发版" >&2
    fi
    echo "$1" >&2
    exit 1
}

release_publish() {
    local version=$VERSION sha=$CANDIDATE base=$GITHUB_SHA tag head highest previous delay
    git fetch --quiet --no-tags "$bundle" "$candidate_ref"
    [[ $(git rev-parse FETCH_HEAD) == "$sha" ]] || { echo "$bundle 与通过测试的提交不一致" >&2; exit 1; }
    release_verify "$base" "$sha" "$version"
    tag=$(remote_ref "refs/tags/$version")
    [[ -z $tag || $tag == "$sha" ]] || { echo "$version 已指向其他提交 $tag" >&2; exit 1; }
    release_draft

    # 升版提交和标签要么一起写入，要么都不写入。推送结果不明时先核对远端再重试
    for delay in 0 3 10 20; do
        sleep "$delay"
        tag=$(remote_ref "refs/tags/$version")
        [[ $tag != "$sha" ]] || break
        [[ -z $tag ]] || release_abort "$version 已指向其他提交 $tag"
        head=$(remote_ref "refs/heads/$branch")
        [[ $head == "$base" ]] || release_abort "发版期间 $branch 有新提交，没有写入任何内容，请重新发版"
        highest=$(highest_tag)
        release_newer "${highest:-v0.0.0}" "$version" || release_abort "已有更新的版本 $highest"
        git push --atomic --no-follow-tags "$remote" "$sha:refs/heads/$branch" "$sha:refs/tags/$version" || true
    done
    [[ $(remote_ref "refs/tags/$version") == "$sha" ]] || { echo "升版提交没有推送成功，请重跑失败的任务" >&2; exit 1; }

    highest=$(highest_tag)
    [[ $highest == "$version" ]] || { echo "已有更新的版本 $highest" >&2; exit 1; }
    release_retry gh release edit "$version" --repo "$GITHUB_REPOSITORY" --draft=false --latest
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
