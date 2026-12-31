[← 返回 README](../README.md)

# 测试与发版流水线

PR 在四个平台各测一次，合并到 main 后不再重复测试，发版时再测一次。

## 发版

合并到 `main` 后执行一次 `./git_tag.sh`。它和 `./release.sh` 是同一个入口：在本机只触发 Actions 的 `Release_Build`，不改文件。指定版本用 `./git_tag.sh vX.Y.Z`，不写就自动加一。需要登录过 `gh` 且有写权限，也可以在 Actions 页面手动运行。

| 步骤 | 做什么 | 失败后 |
|---|---|---|
| Pin | 定下要发布的提交和版本号 | 仓库没有变化 |
| Build | 四个平台测试这个提交 | 仓库没有变化 |
| Release | 把版本号、changelog 和标签一次推上 `main`，再公开 Release | 标签已推送的，重跑会接着公开 |
| RemoveOldRelease | 只保留最近两个版本 | 不影响发版结果 |

- **失败后怎么办**：临时故障在原运行点 **Re-run failed jobs**；代码有错就修好合并，再执行一次 `./git_tag.sh`，仍用同一个版本号。
- **发版期间不要往 `main` 合并**，否则最后的推送会被拒绝，要重新执行 `./git_tag.sh`。
- **只演练**：在 Actions 页面勾选 `dry_run`，只测试，不提交也不发布，fork 上也能用。
- **版本号什么时候改**：四个平台全部通过后，由 `git_tag.sh` 最后一步写进 `config/config.go`，和 changelog、标签一次推送。测试时只改临时副本。平时不要手动改 `ProjectVersion` 或新建 `changelog/v*.md`。
- **最后一步，核对线上线下一致**：Release 公开后，在本机 `main` 执行下面几行。

  ```shell
  gh repo sync <你的账号>/xjbBox -b main   # 直接克隆主仓的跳过这一行
  git pull --ff-only
  git fetch https://github.com/0xdevelop/xjbBox.git --tags --force   # latest 会移动，同步 fork 不带标签
  git log -1 --format='%H %D'
  git ls-remote https://github.com/0xdevelop/xjbBox.git main latest
  ```

  本地 `main`、`origin/main`、主仓 `main`、新版本标签和 `latest` 应是同一个提交，`config/config.go` 和 GitHub 的 Latest 都是新版本号。

`release.sh` 负责串联，开头几行是本仓配置；`git_tag.sh` 只在全部通过后收尾；各平台测什么写在 `.github/scripts/test.sh`。

## runner

发版时 Mac 没排到机器，`requeue.yml` 只重排没排到的任务：第 1、3、5、7 次用 GitHub 官方机器，第 2、4、6、8 次用自建机器，自建机器 2 分钟没接单就换回官方。测试没通过或被人取消的不重排。PR 只用官方机器，因为仓库公开，PR 里的代码不可信。

自建机器的条件：

- 标签为 `self-hosted`、`macOS`、`ARM64`，装好 Xcode 命令行工具。装了 Rosetta 才会运行 Intel 版测试，没装时只编译。
- 组织设置里，runner 组要允许本仓库使用，并勾选允许公开仓库。没有放行时 runner 显示在线，但不会接单。

修改发版脚本后执行 `python3 .github/scripts/test_release.py` 和 `python3 .github/scripts/test_requeue.py`。
