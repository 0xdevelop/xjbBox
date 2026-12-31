[← 返回 README](../README.md)

# 测试与发版流水线

## 发版

合并后，在最新的 main 上执行 `./git_tag.sh`，它只算出版本号并触发 Actions 的 Release，不改文件也不提交。需要登录过 `gh` 且有写权限，也可以在 Actions 页面手动运行 Release。指定版本用 `./git_tag.sh custom vX.Y.Z`。

| 步骤 | 做什么 | 失败时 |
|---|---|---|
| Prepare | 查这个提交在 main 上的测试结果，还在测就等它结束；生成改好 `ProjectVersion` 和 changelog 的升版提交，只存在流水线里 | 仓库没有变化，修好后重新发版，仍用同一个版本号 |
| Testing | main 上没有测试记录时才执行，四个平台测试升版提交 | 同上 |
| Release | 建好 Release 草稿，把升版提交和版本标签一次推上 main，再公开 Release、移动 `latest` | main 有新提交时不写入，重新发版即可；已写入后中断的，点 Re-run failed jobs 接着发布 |
| RemoveOldRelease | 只保留最近两个版本 | 不影响发版结果 |

- 升版提交只改版本号和 changelog，所以 main 上测过的提交不再重复测试，不用再排 Mac。
- 不要手动改 `ProjectVersion` 或新建 `changelog/v*.md`，两者都由流水线写入。
- changelog 从最近一次成功的 Release 算起，中间发布失败的改动会一并列出。
- 发版期间不要往 main 合并，否则这次发版会停下，也不再重排。
- 升版提交的作者是触发发版的人。fork 不会发版。

## runner 的选择

优先用 GitHub 官方 runner。官方 15 分钟没有分配到机器时任务会失败，`requeue.yml` 只重跑没排到的那几个任务，已通过的不重跑，后续步骤在同一次运行里继续。

| 次数 | Mac 任务使用 |
|---|---|
| 第 1、3、5、7 次 | 官方 runner |
| 第 2、4、6、8 次 | 组织自建 runner，15 分钟没有接单就取消并换回官方 |

- 只处理没有排到 runner 的失败。测试没通过、被人取消的运行不会重跑。
- PR 只用官方 runner，因为仓库是公开的，PR 里的代码不可信。
- 尝试 8 次仍排不到时报错，需要手动重跑。手动重跑也按上表选择机器。
- 其他平台有了自建 runner 后，在 `test.yml` 对应的一行加 `selfHosted` 标签即可。

## 自建 runner 的条件

- 标签为 `self-hosted`、`macOS`、`ARM64`，装好 Xcode 命令行工具。
- 组织设置里，runner 组要允许本仓库使用；公开仓库还要勾选允许公开仓库。没有放行时 runner 显示在线，但不会接单。
- 装了 Rosetta 才会运行 Intel 版测试，没装时只编译。

修改重跑逻辑后执行 `python3 .github/scripts/test_requeue.py`，修改发版脚本后执行 `python3 .github/scripts/test_release.py`。
