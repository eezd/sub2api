---
name: sub2api-upstream-release
description: 固定 ranxi2001/sub2api 正式版本与源码，合并并检查 Sub2API 开发线，经 Gitea Manual release 私有发布 custom.N。公开分发由操作者另行启动 Manual GitHub sync，生产部署独立进行。
---

# Sub2API 上游同步与 Gitea 私有发布

## 范围与授权

- 读取适用的 `AGENTS.md`、本地 `MEMORY.md`、`CONTRIBUTING.md` 和[发布指南](../../../deploy/GITEA_RELEASE.md)。核对 `git worktree list`、`git status -sb`、目标 HEAD、远端完整 SHA 与可信 `main` 的 `.gitea/workflows/`、`scripts/`。旧 Forgejo 工作流、历史 GitHub 工具和本地跟踪引用不能证明当前状态。不要运行 `tools/upstream_release.py` 或改写其历史状态。
- 上游固定为 `https://github.com/ranxi2001/sub2api`，主仓库为 `https://git.134333.xyz/eezd/sub2api`。默认“发布新版本”仅指 Gitea 私有发布。用户明确要求完整同步发布时按授权合并、提交、快进、派发和验收。单独分析、更新技能或查版本不授权写入。
- 保持 Gitea 的登录限制和可见性设置。即使 API 显示仓库 `private=false`，站点也可能禁止匿名访问。Gitea 的 Git、API、附件和镜像均使用认证验收。匿名访问失败不阻止私有发布，认证失败或摘要冲突必须停止。
- `Manual GitHub sync` 由操作者准备好公开时单独启动。私有发布不派发同步，不向 GitHub、GHCR、上游或 `production` 推送，不启用 GitHub Actions。生产迁移、部署、启停服务、通知和修改共享 Runner 均不在本技能范围。

## 固定来源与合并

1. 核实用户指定或最新的上游正式 Release，排除草稿与预发布。记录 TAG 对象及剥离后的完整 commit。默认同时固定上游 `production` 完整 SHA，并核实正式 TAG commit 是它的祖先。披露 TAG 后的额外提交数和主要变化。用户明确只要 TAG 时只合入剥离提交。来源冲突时先核实，不在过程中追新。
2. 在本地 `MEMORY.md` 记录计划、来源、开发线、范围和接续状态。区分计划与完成。保留用户原有修改和未完成的合并，必要时从已回读的 Gitea `dev` 建立独立工作树。不要自动 stash、reset、clean、读取原有 data 或覆盖用户成果。
3. 只拉取需要的对象，不导入全部上游 TAG，不替换 origin。按完整 SHA 合并并保留双父历史，不重写公开历史。逐处处理冲突，保留自有 Chat、生图工具台、安装和更新来源、reauth、网关和计费约束。不恢复已撤销的 `0489a5bf6`。上游 GitHub 工作流仅归档。已发布 SQL 禁止修改、删除或重命名。审查迁移、依赖、构建入口、管理员新功能提示和实际调用链。
4. 同轮更新 `scripts/manual-release.py` 的上游正式 TAG 与剥离 commit、相关测试和发布指南。检查目标 SHA 的祖先。按贡献指南运行定向验证、必要的 Ent/Wire 生成、发布控制离线回归及 `git diff --check`。本地限制内存、禁交换并控制并发，完整发布检查交给现有隔离 Runner。不要重复构建、连接生产服务或执行生产迁移。
5. 只暂存核实的路径，显式排除 `:(exclude,glob)**/MEMORY.md`。提交前单独检查 `git diff --cached --name-status -- ':(glob)**/MEMORY.md'`，即使已跟踪也不能纳入提交。复核暂存区、生成文件、权限、敏感内容和未跟踪项。使用英文提交，不加 AI 署名。提交后核实父提交、树、上游祖先和排除结果。
6. 按授权和分支保护依次交付 `dev` 和可信 `main`，每次写入前核实远端基线和祖先，禁止强推或推送全部 TAG。远端变化先核对。推送后回读完整 SHA、源码树及发布控制脚本。来源分支不能替换可信控制器。

## 单次私有发布

- 只从可信 `main` 启动 `.gitea/workflows/release.yml` 的 `Manual release`。填写已获授权的 `source_branch` 和刚回读的完整 `source_sha`。不手填版本或请求 ID。与同步共享串行组，不取消旧任务。`scripts/resolve-release.py` 冻结分支 HEAD、输入、请求 UUID、run/attempt 和控制 SHA。
- `v<正式上游版本>-custom.N` 由控制器按同基础远端 TAG/Release 数字最大值加一，失败 TAG 留存占号。已完成的同源码版本只验证复用。不手动打 TAG、重放派发、推空提交或重建历史原件。超时或结果不明先回读唯一任务和产物。记录全局 run ID、attempt、网页链接、请求 UUID、来源和控制 SHA。
- 工作流认证仅来自入口显式映射的 Secret。私有发布只使用 `RELEASE_TOKEN`，禁止继承宿主令牌、凭据助手或 Registry 登录状态。认证限定到正确来源，不能跨站重定向或输出令牌。构建与测试使用本次专属 TLS DIND，候选不得接触发布凭据、父引擎、生产 socket 或构建证书。按 run/attempt 核验限额与清理，只清理本任务资源。

## 验收与接续

- 核实任务成功及正式、非预发布的 Gitea Release。认证回读注解 TAG、剥离 SHA、原始 `build.json`、任务身份、附件集合、大小和 SHA256。schema 6 共四件，含 Linux amd64 包、`SHA256SUMS`、`build.json`、最后写入并回读的 `release-complete.json`。标记须绑定原始 build 字节哈希、版本和源码 SHA。
- 使用隔离认证核对 `<version>-amd64`、版本索引、子清单、镜像层和包内程序。先发布架构标签，再发布 index-only 主版本。认证核验和草稿校验通过后才能转正式。完成标记回读后按已验收主线祖先维护 `latest`，不建 latest Git TAG，不回退或认领未知别名。区分原生运行、交叉编译和模拟执行。
- 保留旧版本原有 schema、附件、架构和证明，不补造旧标记、标签或历史记录。失败时区分配置、测试、构建、上传与验收，保留已写状态。schema 6 未完成版本缺少独立任务证据时禁止手动清理或重放。依据可信控制器和实际证据处理恢复，详见发布指南。
- 独立公开同步使用 `.gitea/workflows/sync-github.yml`，会推送执行时的 `main`、可达历史、范围内标签和已验收版本。Gitea 来源用认证读取，GitHub 目标必须公开且 Actions 已关闭，GHCR 版本和 latest 必须通过认证及独立匿名摘要校验。保留原件，转换 GitHub 正文链接，不公开内部完成标记。不得串入私有发布。
- 更新本地 `MEMORY.md`，交付时注明固定来源、额外提交、合并和控制 SHA、验证范围、版本、任务、验收结果、阻塞和未执行项。明确区分 Gitea 私有发布、GitHub 公开分发和生产部署。
