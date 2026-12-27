# Gitea 手动发布与 GitHub 分发

Gitea 用于内部准备和私有发布，`main` 承载可信发布控制，`dev` 用于开发。GitHub 和 GHCR 用于公开分发。新发行仅提供 **Linux amd64 程序包和 Docker 镜像**。普通 push、PR、TAG 和 Gitea 发布成功都不会触发公开分发。GitHub Actions 保持关闭。

Gitea 站点要求登录。仓库 API 返回的 `private` 字段不能单独说明站点的匿名访问策略。两个流程都使用临时认证读取 Gitea，保持站点、仓库和包的可见性设置不变。Gitea 的访问限制由站点管理，工作流不会主动设置或修改它。

## 两个独立手动入口

| Gitea Actions 页面 | 输入 | 职责 |
| --- | --- | --- |
| [Manual release](../.gitea/workflows/release.yml) | `source_branch` 默认 `main`；`source_sha` 可选完整 40 位 SHA | 检查固定来源，构建 Linux amd64 包和镜像，认证验收后仅在 Gitea 发布 |
| [Manual GitHub sync](../.gitea/workflows/sync-github.yml) | 无自定义输入 | 操作者准备好公开时单独启动，将已验收原件复制到 GitHub/GHCR，不重建 |

工作流位于 `.gitea/workflows/`，使用 `gitea.*` 上下文，控制代码 checkout 到本次完整 `gitea.sha`，仅允许可信 `main` 启动。来源分支不能替换控制脚本。两个入口共用静态 `sub2api-delivery` concurrency group，`cancel-in-progress: false`；不新增 CLI、嵌套 dispatch、自动提升或串联同步。

启用前须回读获授权 main 的完整 SHA，核对仓库保护、工作流扫描路径、所有可触发引用及仓库串行行为。`.forgejo/workflows/` 已迁走；历史 `.github/workflow-archive/` 保持非扫描归档，不激活 GitHub 工作流。不注册、重启或改造共享 Runner。代码交付、可信 main 安装、真实发布、独立同步和生产部署分别验收、分别授权。

## 来源冻结和 custom.N

`scripts/resolve-release.py` 在任务开始时冻结远端来源分支 HEAD，生成规范化输入、请求 UUID、候选及控制完整 SHA、run/attempt 的 `RELEASE_CONTEXT`；可选 SHA 必须从冻结 HEAD 可达。网页不接收版本号、请求 ID 或控制 SHA，排队前不预留 N。控制器只接受同一可信 main、同一 run/attempt 的上下文，不在发布途中重新解析可变分支。

版本沿用 `v<已集成 ranxi2001 上游正式版本>-custom.N`，不用日期-SHA，也不借发布自动升级上游。本轮固定：

- 正式 TAG `v2.32.6`，注解对象 `91cb514a413695436136fbdf2eca7744bf954bad`。
- 剥离 commit `f66f699136666f1439f09d144f1a0226c072ef16`，候选必须包含该祖先。
- 实际合入上游 production `9617f44513ccb9494a1c6694acfd9531d8ed13c1`，包含 TAG 后的 53 个提交，涉及自定义 API、计费表达式、链动支付、模型广场与 Responses 转发内存等。迁移 459 至 461 也在此范围内。发布控制器不会拉取或更新上游。

串行控制器按同基础版本远端 TAG/Release 的**数字**最大 N 加一，无记录时从 1 开始。失败 TAG 保留并占号，不删除、不复用。同完整源码 SHA 已有有效完成版时只验证复用，不改分支、正文、元数据或原件。未来升级 pin 必须同时更新源码、测试及本文，核实实际集成和祖先关系。

## schema6 单平台契约与历史隔离

新 `build.json` 使用 **schema 6**，保留 schema5 的完整来源冻结、输入、source/control SHA、请求 UUID、run/attempt 证明，并限定：

- 一包：`sub2api_<version>_linux_amd64.tar.gz`。
- 一镜像平台：`linux/amd64`，保留含一个 amd64 子清单的 OCI index。
- Gitea 正式 Release 共 **4 个附件**：程序包、`SHA256SUMS`、`build.json`、最后写入的 `release-complete.json`。`image.oci` 仅临时用于 Registry 上传，不是附件。
- 镜像先发布可读 `<version>-amd64`，再 index-only 发布 `<version>`，不创建 `-arm64`。

读取无 schema、schema4、schema5 的旧完成版时仍要求原六包和双平台，以及各自原始 TAG/build/marker 证明；不把新单平台产物伪装成旧 schema，不改写旧证明。未知 schema 拒绝。所有 schema 的已验证 main 参与分叉阻断，只有符合新来源证明的 schema5/6 完成版可维护 latest。

新 Gitea 实例不要求旧 Forgejo Release 存在。发布和同步控制器默认 `HISTORY_MODE = 'gitea'`，不会启用旧摘要的首次承接特例；同步若发现冻结旧清单内的来源 Release，明确停止，不能悄悄跳过已有历史证明。单有历史 Git TAG 不等于历史 Release。目标已有旧档案不由新模式写入或修复，清单外无证明正式版仍是非零缺口。

仅针对明确批准的旧部署，才可在可信控制代码中显式配置 `HISTORY_MODE = 'forgejo-imports'`。该模式完整核对未改动的 [`scripts/delivery-history.json`](../scripts/delivery-history.json)：两端确切仓库、16 版、128 附件、6,224,072,508 字节、TAG 对象与 commit、Release/附件 ID、正文哈希、Forgejo UUID、原件 SHA256。必须在任何目标写入前全部通过；Forgejo 原件流式复核会产生约 6.22GB 下载流量，GitHub 入库 digest 必须一致。不补 marker、不重建五包/reauth、不覆盖原件；不自动扩大清单。

旧导入模式的唯一旧 latest 摘要授权仍只适用于清单绑定的两端确切引用、摘要、源码边界及唯一首个 schema5 main 完成版；不得用于 schema6、dev、其他摘要或第二个新 main 完成版。旧 schema 的 main 仍参与分叉阻断，首次真实承接验收后才移除 alias 授权。新 Gitea 默认模式不承接该授权。

## 显式认证

| 入口 | Secret | 控制步骤环境变量 |
| --- | --- | --- |
| 发布 | `RELEASE_TOKEN` | `GITEA_RELEASE_TOKEN` |
| 同步 | `RELEASE_TOKEN`、`MIRROR_TOKEN` | `GITEA_TOKEN`、`GITHUB_TOKEN` |

缺少显式 Secret 在远端写入前失败。API、精确 HTTPS 仓库 Git 和 Registry 分别使用临时认证；Registry 密码通过 stdin。0700 临时目录、0600 文件，隔离 HOME/XDG/Git 全局配置，禁用宿主 helper/登录文件回退及交互认证。Git/构建子进程剥除 Token；候选从不接触发布凭据。不使用本地文件锁替代 Actions 串行，不把认证目录当缓存或 checkpoint。日志不得输出 Token、TLS 私钥或认证文件。

## Runner、候选与真实业务门禁

目标平台为 **Gitea 28.4.0、Runner 6.2.0**，使用 `docker` 标签、`node:24-trixie` 控制容器及本任务临时目录。平台版本和 Runner 在线不等于本轮工作流实跑通过。

- `scripts/release_engine.py` 在**不注入发布 Secret**的 bootstrap 步骤中，仅用 Runner 自动提供的独立非生产父 DIND socket 引导本 run/attempt 专属 TLS 构建 DIND；不接宿主生产 socket，不改共享 Runner、`valid_volumes` 或父证书，不挂宿主证书。父命令使用独立空 HOME/Docker 配置和环境白名单，不继承 Token、helper、authfile 或 context。
- 当前 job 的 `HOSTNAME` 仅作 12/64 位容器 ID 选择器；检查完整 ID、运行态及非 host PID/network，并在该完整 ID 内 `exec readlink` 比对当前进程的 PID/network namespace 身份。只从已确认 job 的网络读取唯一可用的自定义 local bridge；没有、多个或默认 bridge 均停止，不猜 Runner 名称、ID、IP 或遍历其他 job。
- 构建 DIND 固定使用下述测试 DIND 的同一镜像摘要，带精确 run/attempt 标签和匿名证书/数据卷，加入 job 已有网络并使用本 run 的 DNS 别名，不发布宿主端口。三份客户端证书均非空且 daemon ready 后，单次 `docker cp` 到任务私有目录（目录 0700、文件 0600），再有界只读等待 TLS 连接。控制器仍只接受显式 `tcp://sub2api-build-<run>-<attempt>:2376`、`DOCKER_TLS_VERIFY=1`、本任务 `DOCKER_CERT_PATH` 及原生 Linux amd64；不能回退明文 2375、socket、默认 context 或 `DOCKER_CONTEXT`。连接检查先于 Registry 登录。
- Buildx 使用本任务具名 context/builder，context 显式绑定 TLS endpoint/CA/cert/key；metadata 位于独立任务目录，不随认证或匿名检查的 HOME/DOCKER_CONFIG 切换而丢失。构建/父连接和证书不传给候选。
- 真实 Testcontainers 使用任务专属 privileged 测试 DIND，固定 `docker:29.10.0-dind@sha256:4bbc7223f81db790097c6dea42fb93e05b8fead4f0431fbe6ccaba6e8473201c`，隔离网络、匿名数据/证书卷，无父证书/socket、宿主端口。privileged DIND 共享内核，不宣称虚拟机沙箱。
- 仅把测试 daemon 的三份临时客户端证书复制给候选，文件 0444、子目录 0755、scratch 外层 0700。候选连接自身网络别名 `docker:2376`、`/work/test-docker-certs`，`TESTCONTAINERS_HOST_OVERRIDE=docker`；不连接 Runner 父 daemon。
- 固定源码通过 `git archive` / `docker cp` 传给非 root `node` 候选，无 `.git`、发布凭据、父证书、生产数据、宿主 bind mount，保留 cap-drop ALL 和 no-new-privileges。数据库和 Redis 使用隔离夹具。
- 专属构建 DIND 及其子容器共用 12 GiB 内存和 4 CPU 上限，内存加交换空间总限额为 12 GiB。引导时使用私有 cgroup 命名空间读取 cgroup v2 的 `memory.max` 和 `memory.swap.max`，未核实 12 GiB 和零交换空间即停止并清理。候选构建容器另限 10 GiB、3 CPU、零交换空间。限制不修改共享 Runner。
- 候选先检查工具链、测试 Docker TLS 连接及 PostgreSQL / Redis 端口。前端冻结安装、lint、类型检查和全量 Vitest 通过后，依次执行后端单测、lint、集成测试、前端构建和打包。Go 使用 `GOFLAGS=-p=1`、`GOMAXPROCS=3` 和 `GOMEMLIMIT=7GiB`，Node 单进程老生代上限 6144 MiB。Vite 写入后端内嵌目录，不与 Go 测试并行。
- 后端 `test-unit` 和 `test-integration` 均使用 `TEST_FLAGS='-timeout=30m'`（每个包），保留完整 `./...`、断言和用例自身超时。保留 Linux amd64 裸二进制 version/health/setup/login/UI smoke。候选结束后输出各阶段结果和耗时秒数，用于诊断。
- 镜像 Dockerfile 和入口脚本取自可信控制提交；`backend/resources` 从冻结候选 Git 树读取普通文件，与程序包 `resources/` 逐文件比对路径和 SHA256。缺失、额外、重复、内容不符或链接均在 Buildx 前拒绝。
- 对**最终 OCI 原件**转 Docker archive，导入本次非生产 TLS 引擎；以默认 ENTRYPOINT、无网络及有界资源运行 `-version`，核对版本和完整 commit。不覆盖入口、直接调用内部二进制、重建或提前推 Registry。该 smoke 不是镜像数据库/health/旧库升级的替代验收。实际 skip 须如实记录。
- `umask 077` 保护凭据，仅镜像公开上下文保留源码 mode，入口显式 `COPY --chmod=0755`。裸二进制实测 182,673,568 字节已超过旧 180MB 限额，现限定 **小于 256,000,000 字节**；附件和单 OCI blob 仍小于 **90,000,000 字节**，没有放宽上传预算。
- 候选失败完整日志按 8192 字节分块 `repr` 转义，保留最早错误和栈，不解释候选工作流命令。临时日志不作为附件。
- 控制器 finally 与工作流 always 取消兜底先清理构建引擎内本次 run/attempt 的容器、匿名卷、网络、候选/检查镜像及 builder/context，再通过独立父连接复核临时构建 DIND 的精确名称、run/attempt 标签和固定镜像，删除该容器及经标签回读确认的匿名卷，最后移除证书、metadata、认证和临时目录。bootstrap 在任何父写入前记录本任务归属，半途失败和取消兜底可找回资源；没有容器不代表匿名卷不存在。复用 job 的网络不删除；不做全局 prune、重启共享服务、自动重试写入、Generic 暂存、分片或跨任务缓存。

## 发布顺序与 latest

先构建并校验程序包和 OCI，再完成原生冒烟检查，随后创建草稿与上传。先上传 amd64 子标签，再以 index-only 方式发布版本索引。使用本次任务的 Gitea 凭据回读版本索引、平台列表、各子清单和架构标签，逐项核验摘要。复用旧版本与维护 `latest` 也使用认证读取。Gitea 不要求匿名下载。

镜像与草稿附件通过核验才转正式，再次核对原件，最后写入并回读完成标记，绑定原始 `build.json` 字节哈希。转正式前认证失败或摘要不符时保留草稿，不写完成标记，不推进 `latest`。损坏的完成标记不能降级为 unfinished。

完成读回后，只有 main 请求且实际发布/复用记录来自 main，才能按所有已验收 main 的源码祖先维护 latest。dev、历史回退、分叉或未知别名停止；新 Gitea 默认不采用旧摘要特例。Gitea latest index-only 复用已核对的子清单，不建 latest Git TAG，不恢复主/次版本滚动别名。GitHub/GHCR latest 仅由独立同步维护。

## 恢复与未知结果

**本轮 schema6 未完成恢复严格 fail-closed。** Gitea 28.4 的 run 响应是 `workflow_runs`、`id/run_number/run_attempt/path/event/head_branch/head_sha/status/conclusion`，没有原 workflow inputs，不能使用旧 Forgejo `event_payload/workflow_id/commit_sha` 推断。旧 run/attempt 的可信 `Resolve source once` 独立步骤日志 API 尚未核实，因此 schema6 未完成记录零删除报错，不使用待删 `build.json` 自证归属，不猜 API。正常发布和有效完成版复用不受影响；解除该限制需要后续单独核实独立证据、实现并回归，不能人工改 marker 或强行删除。

旧无 schema/schema4/schema5 恢复仅保留原平台严格证据规则：原注解 TAG、源码/控制 SHA、请求、原事件/run/attempt、创建主体、任务终止和无其他写入。**先验收替代构建，再精确删除**。构建前后及删除前比较稳定指纹：Release/附件 ID、类型/大小/正文/状态、TAG 对象/剥离 SHA、原始元数据哈希、包身份、镜像三个标签及摘要；下载计数和顺序不作为身份。真实变更、归属不明、未知标签、完成证据或 DELETE 结果未知时停止零重放。删除后读回，失败 TAG 保留，新 N 从原完整 SHA 全量构建，不接管旧付费业务或恢复旧原件。

网页/API 超时先按请求 UUID、run/attempt、source/control SHA 核对唯一任务，不额外 dispatch、自动重跑或批量删除。发布不授权生产部署或迁移；二进制回滚不撤销 SQL。

## 准备好公开后单独同步 GitHub

在 Gitea Actions 选择 `Manual GitHub sync`，从 `main` 启动。该操作会公开执行时的 `main` 及其可达历史、范围内的标签和符合条件的全部已验收版本。没有单版本选择器。手动启动前确认 `main` 上的内容都可以公开，包括最近一个发行版之后的提交。如仍在准备，请暂缓同步。

同步时 Gitea 的原件、版本镜像、架构标签和 `latest` 使用认证读取。GitHub 目标仓库必须公开。GHCR 版本及 `latest` 都必须通过认证和独立空 authfile、临时 HOME/XDG 下的匿名读取，验证索引与子清单摘要。版本镜像无法公开读取时，新建的 GitHub Release 保持草稿。

`scripts/sync-github.py` 保持仅标准库、自包含脚本，`runpy.run_path()` 读取 `USE_LFS` 无需 PYTHONPATH；安全边界与发布 helper 同步回归。另行授权启动无输入入口，范围仅获准 main 及可达的已验收正式 TAG/Release/镜像，不公开 dev、不更新 production、不强推、不改写旧分发。

任何目标写入前先核对 GitHub Actions 关闭、权限、历史模式和 main/latest 最小证明，实际写 latest 前再查 scope 外 main 证明与分叉。API Token 可用不等于 Git 推送权限。schema6 每版只复制 **3 附件**（一包、SUMS、build），不复制内部 marker；旧 None/4/5 仍八附件。GHCR `--all --preserve-digests` 保留当前 schema 的全部子清单：schema6 一个、旧版两个。认证及独立匿名索引/子清单成功才转正式；全部验证且无历史缺口才能推进 latest，部分成功仍报告总失败。

GitHub 草稿、发布回读和重跑使用同一份目标正文。`scripts/sync-github.py` 先将当前 Gitea 仓库的完整网页地址换成目标 GitHub 仓库地址，保留提交 SHA、比较区间、查询参数、锚点和第三方链接。替换后超过 125,000 字符才截短，优先按段落或完整行切分，尾注指向 GitHub 对应 TAG 的提交历史。保留 Gitea 原文、原附件及旧档案哈希。验收仅允许 CRLF/LF 差异，标题、空格和末尾换行保持严格校验。

`LEGACY_NOTE_IDS` 仅允许列明的 5 个已发布 GitHub 版本按原 TAG 和 Release ID 保留与来源完全一致的旧正文。新版本、草稿和重建的同名版本均须使用转换后的正文。同步不自动覆盖已有发布说明，历史正文修订需单独授权并回读核对。

GHCR 首次 private 不自动改可见性、删包重建或虚构 REST 参数；确有需要且获授权时人工将确切包设 Public，再匿名验收。

## 离线验证与未验证边界

```sh
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p 'test_*.py' -v
PYTHONDONTWRITEBYTECODE=1 python3 .github/release-tools/test_release_matrix.py
bash -n scripts/build-release.sh scripts/package-release.sh
git diff --check
```

离线测试使用临时 Git 历史、HOME、合成 Secret、模拟 API/Registry、合成 OCI；不读取真实凭据，不创建 Docker 服务。本地通过不证明新的 Actions 实跑、权限、串行、真实构建、原生 smoke、匿名 Registry 或生产兼容性已验收。新 Gitea 单包也不是旧 GitHub 安装器/升级器/reauth 的直接替代品。

本机构建按[贡献指南](../CONTRIBUTING.md#按改动范围验证)，部署配置、数据及备份按[部署说明](README.md)。不恢复常驻开发服务，不使用生产数据库/Redis/仓库 data。实际启动、迁移、部署、外发消息和同步均需各自授权。
