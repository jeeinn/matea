# Matea 项目 Roadmap

> 本文件由全栈智造专家团于 2026-12-11 对现行文档与代码做只读研判后生成，供维护者（V先生）逐项勾选完成状态。
> **权威口径**：`ARCHITECTURE.md` 是唯一现行架构权威。归档长文 `archived/design-20261210-cross-repo-mission-and-agent-team.md` 的开放对比与「先做 Laravel Go Spike」已被取代；`TASKS.md` 是 backlog 与「明确不做」的权威。冲突时：ARCHITECTURE > TASKS > 其余文档。
> **事实基线**：当前分支 `feat/mission-workbench`（HEAD `76ad4e6`），最新已发布 **v0.12.1**（2026-08-28，`main.go:203` / `web/package.json:3` / `CHANGELOG.md:38`），`[Unreleased]` 尚未打 tag。
> **勾选约定**：`- [ ]` 未完成 → `- [x]` 已完成并在条目末尾补 `✅ 完成于 YYYY-MM-DD`。每项带来源文档行号与代码核对证据。
> **本期原则（V先生定调）**：前期改造不求大而全，留好可扩展余地即可。内核零 Web 框架耦合（`ARCHITECTURE.md:52,484-487`）就是那条「缝」。

---

## 0. 结论先行

| # | 判断 | 严重度 |
|---|---|---|
| J1 | 演进主线是「网关 → 工作台 → 云托管」三级跳，当前**卡在第 1→2 跳的发布闸门**：工作台分支已落地未发布，旧 Assign 入口仍挂在代码与文档里。真正的 P1 完成标准是 `ARCHITECTURE.md:530` 那一句，未达标前一切远景都不启动。 | P0 |
| J2 | 架构文档与代码**是一致的**（四类标记可信）。真正的脱节在周边四份文档：`docs/AGENTS.md`、`DEPLOYMENT.md`、`TASKS.md`、根 `AGENTS.md` 仍把架构明令「待删除」的 Assign/@提及/斜杠命令、admin_token auto_provision、系统 Webhook 当产品入口教学——这是唯一的 P0 级文档脱节。 | P0 |
| J3 | 本期真正的最小 P0 只有 2 项功能 + 1 批文档止血：① 工作台闭环合并发布并验收；② Mission 状态不变量下推存储层、收掉 `force`／显式 status 直写；③ 四份文档加「旧路径待删除」横幅、mcp 口径统一、版本号统一 0.12.1。P0 占比约 11%，无全 P0。 | P0 |
| J4 | 三组演进矛盾里两组的权威答案已拍板（旧入口要删、Laravel Go 不换），冲突根源是旧文档没同步；**只有「云托管是否立项」是真正需要 V先生商业裁决的未决项**。 | P0 |
| J5 | 版本号真相锚定 **0.12.1**。`/health`（`main.go:203`）、`web/package.json:3`、CHANGELOG 三者一致，文档示例里的 0.11.4 属陈旧，非代码缺陷。 | P1 |

---

## 1. 权威口径与文档层级

当文档互相打架时，按下表自上而下裁决：

| 层级 | 文档 | 角色 |
|---|---|---|
| 1 | `ARCHITECTURE.md` | 唯一现行架构权威；四类标记（目标架构／本分支已落地未发布／执行内核保留收紧／代码里待删除）为落地程度真相 |
| 2 | `TASKS.md` | backlog 与「明确不做」权威；mcp transport、拆包、企业网关等以它为准 |
| 3 | `CHANGELOG.md` | 版本号与「哪些已实现」真相；`[Unreleased]` = 已改未发 |
| 4 | `HUB-BACKENDS.md` / `remote-hub-deployment-flow.md` | git_sync 信任模型与凭据契约（后者带实现状态横幅，正文 design 章节降为背景） |
| 5 | `docs/AGENTS.md` / `DEPLOYMENT.md` / 根 `AGENTS.md` | 旧口径文档，待加横幅或改写；不再作为入口权威 |
| — | `archived/design-20261210-…md` | 历史讨论，已被 ARCHITECTURE 取代；建议补「已归档／已被取代」横幅 |

---

## 2. 演进主线：三级跳

| 跳 | 形态 | 面向谁 | 当前状态 |
|---|---|---|---|
| 1 | Gitea AI 工作流网关 | Gitea 用户 | 已跑通（v0.12.1），但被 ARCH 定性为「代码里仍在、待删除的旧路径」，不是产品入口 |
| 2 | 以 Matea 为中心的 AI 协同工作台 | 小型团队与个人（含纯文档/调研项目，`ARCH:33,110`） | **分支已落地未发布**：Project/Team/Mission/Doc/WorkItem/VCSProvider/三段式流/FTS5 项目记忆均已建；闸门 = `ARCH:530` 尚未达成 |
| 3 | 云端托管（多租户 SaaS） | 不愿自部署的团队 | 纯远景：无云控制面，`artifact_path`/`data/` 均为单机存储（`ARCH:16,470-472`） |

主线判断：第 1 跳已跑通但判退役；第 2 跳代码基本就位、卡在发布闸门与清旧账；第 3 跳只有方向边界。近期精力压在第 2 跳闸门，不碰第 3 跳。

---

## 3. 里程碑总览

| 里程碑 | 目标 | 级别 | 范围（不重叠） | 前置 |
|---|---|---|---|---|
| **M1** 工作台最小闭环落地与发布 | 让已写好的工作台闭环可用、状态可信 | P0 | 工作台整体发布；状态不变量下推；`[Unreleased]` 6.4 加固随本次 tag 发布 | 分支合入 master、CI 绿 |
| **M2** 跨仓研发流跑稳（达成 ARCH:530） | 现有 `net/http`+SQLite 上，一条跨仓 Mission 从文档走到分仓 PR，写任务守 6.4 | P1 | 项目 Git 成员；智能体角色二合一；Team 节点去 role_hint/key 生成/分类去枚举；PR 回链 Mission；双仓样例 | M1；真实双仓样例；仓库级 Token |
| **M3** 旧入口下线 + 记忆治理 | 收口信任模型、删除双产品路径、补防腐化 | P2 | 删旧入口/旧账号供给；stale lint；i18n；LLM 可选增强；3.1/3.3/3.4/3.5；2.4.4 E2E（删除前做，否则取消） | M2 判据达成（ARCH:491,530） |
| **M4** 专家团与通用 Agent | 同一工作台跑非研发流，补附件与实时推送 | P3 | swarm_group 执行；非代码 Agent 泛化；公开/私有 + 六类种子；附件存储；Dash 推送 | M3 |
| M5 多 VCS 生态 | 可插拔托管 | P3 | GitHub/Gitee/GitLab 适配器；Git 文档仓冷归档 | M2 + VCSProvider 稳定 |
| M6 底座与云托管 | 远景，单独决策 | 远景 | Laravel Go + Inertia；云托管多租户 + 对象存储 | M2 + 团长/用户拍板 |

> **门槛纪律**：达成 M2（ARCH:530）之前，不换底座、不把旧 Assign 路径产品化、不启动云托管（`ARCHITECTURE.md:530`）。

---

## 4. 分级任务清单（可勾选）

### 4.1 P0 — 本期必须（最小闭环 + 文档止血）

- [ ] **P0-1 工作台闭环合并发布与验收** — 来源 `ARCH:508-515,534`；状态：代码已落地未发布。验收：Release 含单二进制 + checksums；干净 setup → 建 Project/Mission 成功；10/10 次纯文档 Mission（`repos=[]`）走完 `draft→waiting_approval→completed` 且 0 次 Gitea 写调用；CI 全绿。前置：`feat/mission-workbench` 合入 master。
- [ ] **P0-2 Mission 状态不变量下推 `UpdateMissionStatus`** — 来源 `ARCH:187-191,526`；状态：代码缺失（`store/mission.go:140-147` 仍无条件 UPDATE，guard 只在应用层 `dispatcher/mission_pipeline.go:21`）。验收：3 类非法迁移（completed 未 reset 再 Start / 批准带 status=completed / running 直写 completed）各 10 次全部拒绝并返回 HTTP 409；重跑必须先 `reset→draft`。
- [ ] **P0-3 文档止血：旧路径横幅 + mcp 口径 + 版本号** — 来源 `ARCH:5,42,243-274,501-506`；涉及 `docs/AGENTS.md`、`DEPLOYMENT.md`、`TASKS.md`、根 `AGENTS.md`、`remote-hub-deployment-flow.md`、`HUB-BACKENDS.md`、`internal/config/schema.go:292`。验收：上述文档顶部加「旧路径待删除」横幅；mcp「Phase 3.9 回归」统一改为「已取消/明确不做」（依 `TASKS:46,78`）；版本号示例统一占位 `<version>` 或 0.12.x；不改 ARCH 的「仍需仓库级 Token 开 PR」表述（`ARCH:321`）。
- [ ] **P0-4 发布流水线加测试卡点** — 来源 `release.yml`（无 `go test`/`go vet`、无 tag commit 的 CI 状态校验）。验收：tag push 前强制对应 commit CI 绿；release.yml 补测试步骤。责任：发布维护者。**发版动作（commit/tag/push/Release）必须先经 V先生显式确认。**
- [ ] **P0-5 发布加人工确认门禁 G0–G3** — 把「先确认后发版」写进 DEPLOYMENT.md 与 release 流程注释：G0 发版前确认 / G1 tag 前确认 / G2 Publish 前确认 / G3 回滚决策确认。
- [ ] **P0-6 立「UI 缝规约」开发约定（省返工的真正动作）** — 来源：本次 D-3 研判，落实 `ARCH:482,52,486-487`。两条成员一致认定：返工量的决定变量是「代码是否守解耦规约」，不是「底座何时换」。规约四条：① 所有服务端交互只经 `web/src/api/index.js`（现状 99 处已集中，禁 view 内散落 axios/fetch）；② view 只做展示提交、不承载领域规则/状态机（Mission 门禁留后端）；③ 路由仅作 UI 壳、不作领域 API 契约（`ARCH:482`）；④ 内核五包不 import Web 框架、`workflow_run_id` 预留字段不删（`store/mission.go:43`）。验收：新增 view 无内嵌 api 客户端实例、无领域状态机；内核 grep 无 Web 框架 import。零成本、现在就能做，不碰 go.mod。

### 4.2 P1 — M2 达成判据（P1 完成标准）

- [ ] **P1-1 每 Project 一个 Git 成员** — 来源 `ARCH:99,115-120,295-329,519`；状态：代码全库 grep `ProjectGitMember|Co-authored-by` 为 0。验收：写 PR 的 Committer = 项目 Git 成员、trailer 含 `Co-authored-by`；admin_token 不再用于开 PR；只读仓只配读钥匙也能跑分析。前置：VCSProvider（已在分支）、P0-1。
- [ ] **P1-2 智能体与角色二合一** — 来源 `ARCH:124-143,520`；状态：`store/agent.go:38` Role 仍闭集、无 `is_public`/六类种子。验收：创建 Agent 不再出现 role 枚举；WorkItem 携带智能体执行边界；旧同名 Agent 自动供给路径无新增调用。
- [ ] **P1-3 Team 节点只选智能体** — 来源 `ARCH:134,160,521`；状态：`store/team.go:43-52` key 仍手写、RoleHint 仍在、category 枚举仍在 `:12-16`。验收：Mission 启动后改 Team 模板，在途 Mission 行为 0 漂移；新建节点无需手填 key/role。
- [ ] **P1-4 PR 描述回链 Mission** — 来源 `ARCH:239`；验收：每条分仓写 PR 的 body 含 Mission 链接与 WorkItem 归属。

### 4.3 P2 — 旧入口下线 + 治理 + 可选增强

- [ ] **P2-1 删旧入口与旧账号供给** — 来源 `ARCH:243-294,501-506,522`；验收：生产代码 `/webhook/gitea` 入站触发与 `admin_token` 建号调用 0 命中；存量用户迁移说明发布。前置：M2 达成。
- [ ] **P2-2 公开/私有智能体 + 六类内置经典智能体种子** — 来源 `ARCH:132,520`；前置：P1-2。
- [ ] **P2-3 按 source_refs 周期把过期记忆标 stale 的 lint** — 来源 `ARCH:431,524`；状态：字段齐备但无周期任务（全库 grep `Lint` 无实现）。验收：20 条含失效路径记忆 lint 后 100% 标 stale、默认检索排除/降权。
- [ ] **P2-4 i18n 中英双语文案抽出（后端）** — 来源 `TASKS:66-67`、`plan-20260831:4,258-265`；状态：`internal/i18n/` 与 `locales/` 目录均不存在。验收：plan 第 9 节 6 条全通过。**改造注意**：plan 第 1/4 节引用的 5 个文件全部仍存在，但多属待删除旧路径（`ARCH:539-541`），抽取对象应改到 MissionDocument/L3 通知/mission_doc 写回等目标路径。
- [ ] **P2-5 LLM 可选增强 3.4/3.5/3.6** — 来源 `todo:15-17,24-26`（原文已标 P2/非阻塞）；状态：`agent/context.go:121-129` 仍 CJK≈2 估算、无 `summarize.go`、无美元成本上限。验收：3.4 有误差对比单测；3.5 不影响短对话；3.6 超限写回可读错误。
- [ ] **P2-6 轻量可选增量 3.1/3.3/3.4/3.5** — 来源 `TASKS:54-64`（REST 直提任务 / workflow gate 策略化 / 策略 Skill 化 / Cron 扫描）。验收：默认值不变、复用现有框架。3.4 依赖 3.3。
- [ ] **P2-7 真实 Hub 写任务 E2E 验收（2.4.4）** — 来源 `TASKS:40-42`；条件项：属待删除旧入口，若 M3 前已完成删除则取消。验收：真实 OpenCode 环境跑通 workspace 制备→执行→patch→finalize→PR。
- [ ] **P2-8 代码领先文档：git_sync PR head 复用等同步进架构文档** — 来源 `CHANGELOG:8-36` vs `ARCH:391,395` / `HUB-BACKENDS:73`（后者仍写「必须推送 matea/hub-{taskID}」，未反映 PR head 复用）。验收：ARCH §6.4 与 HUB-BACKENDS 补述 PR 续用 head 分支规则，四要素不放松。

### 4.3b P2 — 文档止血（M1，低成本立即做）

- [ ] **P2-D1** `remote-hub-deployment-flow.md` 横幅「mcp 3.9 回归」→「已取消」；shared_path/mcp 三大节移入 archived，正文留链接 — 依 `TASKS:46,78`、D1。
- [ ] **P2-D2** `DEPLOYMENT.md` + `docs/AGENTS.md` 旧路径横幅化、「推荐」降级为「旧路径即将删除」 — 依 D2/D3。
- [ ] **P2-D3** `HUB-BACKENDS.md:4,116` 与 `internal/config/schema.go:292` mcp 注释同步改「已删除/无回归排期」 — 依 D5、补充证据。
- [ ] **P2-D4** 修复 `CHANGELOG.md:199` 指向「DEPLOYMENT.md 迁移段」的断链 — 依 D6。
- [ ] **P2-D5** 版本号展示去固定数字（DEPLOYMENT/AGENTS），锚定 CHANGELOG — 依 D4。

### 4.4 P3 — 后移重项

- [ ] **P3-1 swarm_group 节点真正执行** — 来源 `ARCH:156,525`；状态：仅常量 `store/team.go:24`，`dispatcher/mission_pipeline.go:415` 回落 single_agent。前置：M2/M3。
- [ ] **P3-2 非代码 Agent 泛化 + 附件存储 + Dash 实时推送** — 前置：M3。
- [ ] **P3-3 `/health` 版本由 ldflags 注入** — 来源 release-manager §三（预防性，防再次漂移）。验收：tag、CHANGELOG 最新段、/health 三者一致。
- [ ] **P3-4 文案精修** — 「5 平台（×amd64/arm64）」改准确表述；design-20261210 归档指向保持；容器/云托管文案澄清（D7/D8/D10）。

### 4.5 远景 Roadmap（待裁决后才立项）

| 条目 | 建议窗口 | 前置 | 级别 |
|---|---|---|---|
| 云托管多租户 + 对象存储 + 云控制面 | 第 3 跳；多租户隔离已定要上（D-7②），但整体立项待 D-1 明确形态与窗口 | 运维主体；ICP/隐私/隔离合规 | P3 战略级（多租户隔离**已定要做**，整体立项待定） |
| 多 VCS 适配器（GitHub/Gitee/GitLab） | 平台契约含项目级身份后，M5 排期必做（Gitea 优先支持不变） | VCSProvider 契约含项目级身份 | P3 必做（D-4 已裁决：非硬边界，多 VCS 一定要支持） |
| Laravel Go 换底座 + Inertia | P1 闸门后重评，非当前 | Go 1.26.3→1.27+、CI/发布升级；Broadcasting 可关 | P2 决策 / P3+ 实施 |
| MCP transport 回归（L2 全隔离档） | 仅「跨组织/不允许 Hub 碰 Git」真实需求时 | 先落地 MCP Server（TASKS:75 已延期） | P3 条件触发 |
| 记忆只读 MCP 暴露 / Git 文档仓冷归档 / Embedding RRF | 与上面同窗口 | 依赖 MCP Server / `spec_archive_config` | P3 最不确定 |

### 4.6 MCP Client 能力扩展（D-7 已裁决：内置配置形式）

> **V先生裁决（2026-12-11）**：① 第三方能力包分发 **不做**（插件层冻结）；② 多租户隔离配置 **要上**（联动 D-1 云托管线，见 §4.5 / D-1）；③ 本机 stdio MCP **暂不上**；④ MCP server 定义面 **新增独立配置页**（A2）。
> 专家团确认：现行代码**已是内置配置形式**（`config.yaml: mcp.servers` + `Agent.mcp_servers[]` + `internal/mcp.Registry`，`ARCH:351,548`、`CAP:115-121`），不是新发明。故选「内置配置」= 确认现状 + 补缺口；插件形式冻结。
> 现状能力边界：仅 Streamable HTTP / JSON-RPC 2.0 + Bearer token（`internal/mcp/client.go:14-16,108-129`），**stdio/SSE 尚不存在**（`schema.go:427` 注明 later）。

**V1.0 当期必做（补齐"放在 Agent 管理中"缺口 + A2 配置页）**

- [ ] **MC-1 Agent 管理页补 `mcp_servers[]` 多选 UI** — 后端已就绪（`handlers_agents.go:32,176`），前端 `AgentDetail.vue` 无 mcp 字段（全 web/ grep 无命中）。验收：定义 websearch server 被 Agent A 引用后，A 执行时 ToolRegistry 含其工具（AC-1）；未引用 Agent 不含（AC-2）。
- [ ] **MC-2 新增 MCP Server 配置页（A2 已定）** — 系统配置新增独立 Tab 管理 server 定义（name / URL / 鉴权 / 超时 / `read_only` / token 脱敏），CRUD + 列表；原「config.yaml 唯一定义」改为「配置页为主、config.yaml 兜底」。沿用现有配置脱敏与 `${ENV}` 注入（`config.full-example.yaml:297`）。验收：配置页增删改 server 后，引用它的 Agent 下次装配即用新定义（集中生效 AC-5）；api_key 回显为 `********`。
- [ ] **MC-3 只读门禁：analyze 角色拒绝写语义 server** — 按 `read_only` 标注/角色意图，装配期拒绝并明确提示（AC-4，`CAP:121`、`ARCH:366`）。
- [ ] **MC-4 连接异常可读反馈** — 鉴权失败/不可达/超时 → 任务失败 + 可读错误（含 server name + 错误类型）+ `operation_logs`，不静默降级、不挂起（AC-3）。
- [ ] **MC-5 两段式分离缝（低成本保留）** — 定义段与引用段分离：Agent 只存 name 引用、不内联定义。第三方分发虽冻结，但此缝本就是「配置集中生效」所需，保留不额外增成本。
- [ ] **MC-6 工具名静默覆盖防护** — `tools_mcp.go:13-15` 当前"later servers overwrite earlier"，多 server 同名 `search` 会静默覆盖；装配期冲突告警。

**V1.1 / 云托管阶段（触发条件明确才启动）**

- [ ] **MC-7 多租户隔离配置（裁决：要上）** — 租户级 server 池与配额；MCP 配置随租户隔离，跨租户不可见。前置：D-1 云托管多租户立项（ARCH:470 尚未实现）。这是 MCP 侧对接多租户的接口预留，不早于云托管主体。
- [ ] **MC-8 CallTool 审计钩子** — 复用 `operation_logs`（`registry.go:86-92`），当前 MCP 调用走内网 HTTP 不在沙箱审计覆盖内。多租户下为必需。
- [ ] **MC-9 stdio / SSE transport（裁决：暂不上）** — 触发：本机 MCP 真实需求且接受牺牲零外部依赖。

**冻结 / 明确不做**：第三方能力包分发与插件市场（Q1 裁决不做）、清单式插件包 manifest/version/启停、动态加载热插拔（除非放弃单二进制）、MCP Server（Matea 被外部调用，`TASKS:75`）、`workspace_transport=mcp`（`TASKS:78`）、外部 harness SDK。

---

## 5. 文档 vs 实现核对（四张清单）

### 5.1 缺失功能（文档标要实现、代码确实没有）

| 条目 | 文档出处 | 代码证据 | 级别 |
|---|---|---|---|
| ProjectGitMember / Co-authored-by | ARCH:99,115-120,295-329,519 | grep 0；vcs 仅 provider/gitea；store 无成员表 | P0 |
| Mission 状态不变量下推 | ARCH:189-191,209,526 | `store/mission.go:140-147` 无条件 UPDATE | P0 |
| 智能体角色二合一 + 公开私有 + 六类种子 | ARCH:124-143,520 | `store/agent.go:38` 闭集；无 is_public/种子 | P1 |
| Team 节点去 role_hint/key 生成/分类枚举 | ARCH:134,160,521 | `store/team.go:43-52,12-16` 仍在 | P1 |
| 多 VCS 适配器 | ARCH:99,523,546 | 仅字符串常量，无实现文件 | P1 |
| swarm_group 执行 | ARCH:156,525 | 仅常量，pipeline 回落 single_agent | P1 |
| stale lint | ARCH:431,524 | 字段齐、无周期任务 | P2 |
| i18n | TASKS:66-67 | `internal/i18n/`、`locales/` 不存在 | P2 |
| LLM 3.4/3.5/3.6 | todo:15-17 | CJK 估算、无 summarize、无成本上限 | P2/P3 |
| Laravel Go / 云托管 | ARCH:478-482,470-474 | go.mod 1.26.3 无依赖；无 tenant_id | P3（已拍板延后，非遗漏） |

### 5.2 新功能（代码已有、文档没写清或写反）

| 条目 | 代码证据 | 文档现状 | 级别 |
|---|---|---|---|
| git_sync PR 上发起时复用该 PR 的 head 分支 | `gitsync_pr_continuation_test.go:404-411`、`pr_lookup.go:21` | ARCH:391,395 / HUB:73 仍写「必须推 matea/hub-{taskID}」 | P1 |
| PR 标题取真实标题、剥离重复前缀、溯源 Refs #N | `agents/write_pr.go:111-241` | CHANGELOG:12,24-25 有，ARCH §6 无 | P2 |
| 关联 issue 解析识别 `Refs #N` | `workflow/resolver.go:45-59,259,318-326` | ARCH:278-287 的 Resolver 表未反映 | P2 |
| conversationTarget 会话归因与写回目标分离 | `dispatcher/conversation_target.go:15` | 架构侧未描述 | P2 |
| 评论 footer 用 Agent 名 / PR 文案中文化 / review 状态卡修复 | `dispatcher/comments.go:58-71`、`workflow/policy.go:334-339` | i18n 方案仍把这些中文当「待抽取」对象 | P2 |
| ARCH 标「本分支已落地」的项 —— 核实属实 | `store/sqlite.go`、`api/handlers_workbench.go`、`mission_pipeline.go:21`、`output_sink.go:28,65,74` 等 | 与 ARCH:97-98,508-515 一致，无虚报 | — |

### 5.3 可复用资产（目标架构 100% 复用，不动边界）

框架无关约束：`ARCH:52,486`——`internal/agent`、`agents`、`sandbox`、`llm`、`vcs` 不 import 任何 Web 框架，且在 internal/ 内外部 module 无法引用。已实测无 Web 框架依赖。

| 资产 | 位置 | 复用方式 | 不要改动的边界 |
|---|---|---|---|
| Tool-Use Agent Loop + 工具注册 | `internal/agent/` | WorkItem/mission_analyze 直接调用 | 只读记忆工具不扩成写入工具 |
| git_sync 四要素校验 | `internal/agents/gitsync_*` | Approve 原样保留；换凭据时只把任务级 key 换成项目写 key | 四要素 + base 漂移 fail-loud 一条不放宽；Token 不进 Hub |
| 沙箱 | `internal/sandbox` | 单仓 Task 目录隔离+白名单+超时+审计 | 分支 `matea/` 前缀不变 |
| LLM 注册表与双客户端 | `internal/llm` | OpenAI function-calling 主路径 + Anthropic 对话 | 不认识 response_format 不发送 |
| VCSProvider + Gitea 适配器 | `internal/vcs/provider.go:95-127`、`gitea.go` | 作为其他适配器参照 | 不把 Gitea admin 建号/Assign 状态机塞进接口 |
| HubBackend 异步契约 + OutputSink | `agents/hub_backend.go`、`dispatcher/output_sink.go` | Submit/Poll/Cancel、hub_handles 重接、vcs/mission_doc 分流 | HandleEvent 不复用；未知 hub-* 报错不静默落 builtin |
| 队列/Executor/状态门禁 | `internal/dispatcher/` | 复用队列与 guard；只删 HandleEvent 与斜杠命令 | force 开口按目标收口、guard 下推 store |
| 单 module/单二进制/纯 Go SQLite | go.mod（modernc.org/sqlite, CGO=0） | 保持部署拓扑 | 不提前引入 Redis/MQ/K8s |

### 5.4 需改造（文档矛盾 / 文档与代码不一致）

| # | 矛盾 | A | B / 事实 | 级别 |
|---|---|---|---|---|
| 4.1 | 旧路径被标「待删除」但仍当入口教学 | ARCH:11,42,243-294,501-506 | AGENTS:7,21-29,70-95；DEPLOYMENT:78,367-449；TASKS:40；代码旧路径确实仍在 | P0 |
| 4.2 | Laravel Go Spike 是否当前架构 | ARCH:5,478 明说不是 | design:696,708 用「已拍板」字样 | P1 |
| 4.3 | i18n 抽取对象落在待删除旧路径 | i18n plan:25-29,154-169 | 文件都在但多属待删除（ARCH:539-541）；需改到目标路径 | P1 |
| 4.4 | mcp「Phase 3.9 回归」vs 已取消 | HUB:4,116；RFD:5,56,257 | TASKS:46,78 明确取消；测试断言 mcp 不在合法值 | P1 |
| 4.5 | 版本号漂移 | AGENTS:10、DEPLOYMENT:49,559 = 0.11.4 | main.go:203 / package.json:3 / CHANGELOG:38 = 0.12.1 | P2 |
| 4.6 | 废弃配置措辞不统一 | DEPLOYMENT:604「均废弃」 | schema.go:292 仍「mcp Phase 3」 | P2 |
| 4.7 | 归档长文日期倒挂（2026-12-10 晚于现行 2026-08） | ARCH:5 | TASKS:3 / CHANGELOG 最新 2026-08-28 | P3 |

---

## 6. 待裁决事项（留给 V先生）

> 团队对前三组矛盾的**方向**已有共识，只把需要你拍板的商业/版本问题、以及团队确实无法裁决的，列在这里。

| # | 事项 | 矛盾 / 选项 A | 选项 B | 团队推荐 | 需你决定 |
|---|---|---|---|---|---|
| D-1 | 云托管是否立项 | A 单二进制零依赖，面向小团队个人（ARCH:15,463,474） | B 多租户 + 对象存储 + Broadcasting（ARCH:16,472） | **A 为唯一主线，B 架构隔离远期**；无付费/运维主体不启动 B | ⚠️ **部分裁决 2026-12-11**：V先生定「多租户隔离要上」，D-7 的 MC-7 据此预约租户级隔离。但云托管整体（对象存储/控制面/运维主体）仍未立项——多租户隔离落地形态待定：① 仅 MCP 配置层租户隔离（轻量、可先在自部署多实例做）还是 ② 完整云托管多租户（重项、需运维主体）。**请明确走 ① 还是 ②，以及时间窗口** |
| D-2 | 旧入口删除的版本节点 | A 保留兼容（旧 Assign/@/斜杠 + WorkflowContext） | B 彻底删除，入口只在 Matea 工作台（ARCH:5,11,42,530） | **B**，但作为「P1 完成后的下一版本」而非现在立刻删（ARCH:491） | 绑定哪个版本节点；存量用户迁移公告口径 |
| D-3 | ~~是否现在做 Laravel Go Spike / 提前换底座~~ | A 立即换底座或 Spike（design:435,696,708） | B P1 稳定前不换（ARCH:27,478,527,530） | — | ✅ **已裁决 2026-12-11：接受 B + P0-6 UI 缝规约，不提前换底座**。V先生确认。依据：提前换 = 现在迁移 99 处 api 调用 + 15 个 view（8324 行）到 Inertia，本身即最大返工；返工决定变量是「是否守解耦规约」而非「底座何时换」（`ARCH:482,52,486-487` → P0-6）；Laravel Go 为 0.x Beta + Go 1.27+ 要求。**Laravel Go 换底座维持 M6 远景，以 P0-6 为前置；若将来要提前，须显式 override 本裁决并授权 1 周独立 Spike（不进主干、不改 go.mod）** |
| D-4 | ~~Gitea-first 是否硬边界~~ | ARCH:99,523 多 VCS 适配器「已拍板尚未实现」 | TASKS:84 / MVC 把多平台 Host 列「明确不做」 | — | ✅ **已裁决 2026-12-11：Gitea-first 不再是硬边界，降级为「优先支持」；多 VCS 一定要支持。** 结论：Gitea 保持第一优先支持，多 VCS（GitHub/Gitee/GitLab）从「有客户才启动」的条件项升级为**明确必做**，M5 从条件项转为确定里程碑；`TASKS:84`「明确不做」的多平台 Host 表述需同步修订 |
| D-5 | ARCH:530「写任务仍遵守 6.4」口径 | A 四要素校验不放松即可（现有任务级 key 满足） | B 必须用第 5 节项目写 deploy key + 用户 Token 替换身份 | **A**（符合最小闭环）；项目 Git 成员列 P1 增强、M2 不卡 | 确认 M2 判据按 A 还是 B（影响 ProjectGitMember 是否 M2 硬门槛） |
| D-6 | mcp transport 去留（Hub 工作区通道，≠ MCP Client 能力） | HUB/RFD 注「Phase 3.9 回归」 | TASKS 已取消、测试断言不在合法值 | **以 TASKS 为准 = 已取消**，文档统一改口径（已在 P2-D3） | 若未来有跨组织隔离需求再重开；本项默认无需你介入，仅告知 |
| D-7 | MCP Client 能力扩展形态（Agent 调用外部 MCP） | 插件形式（能力包 / 动态加载） | 内置配置形式（config 定义 server + Agent 按 name 引用） | **A 内置配置形式**：现行代码已落地（`ARCH:351,548`、`CAP:115-121`、`internal/mcp/registry.go:20-29`） | ✅ **已裁决 2026-12-11：选 A**。四项子裁决：① 第三方分发/插件层 **不做**（冻结）；② 多租户隔离 **要上**（见 MC-7，联动 D-1）；③ 本机 stdio **暂不上**；④ MCP server **新增独立配置页**（A2）。详见 §4.6 |

**待确认假设（不影响本期 P0，影响远景窗口）**：时间预算/发布窗口、是否有云运维主体、是否有移动端诉求、是否有第二 VCS 付费客户。

---

## 7. 发布与回滚门禁（体现 V先生硬性规则）

**发版动作（commit / tag / push / GitHub Release）必须先显式确认，不得擅自执行。**

```
G0  文档/代码改动 commit 前：显式确认改动范围
G1  git tag -a vX.Y.Z && git push origin vX.Y.Z 之前：确认 CHANGELOG 段、CI 绿、版本号一致
    —— tag push 本身即发版动作，必须先确认
G2  CI 出 draft 后、点 Publish 之前：确认制品清单/checksums/发布说明
G3  发布后 T+30min / T+2h / T+24h 观察，异常走回滚
```

- **回滚场景 A（产物问题）**：问题版本 Releases 标 draft/下架（≤5min）→ 置顶回滚指引 → 用户侧回退上一二进制；0.11.0 更名涉及 `gateway.db→matea.db` 手动复制（`CHANGELOG:199` 断链待修）。
- **回滚场景 B（换底座/云托管，远景）**：双跑+影子流量 → 关新底座开关 → 切回 net/http+SQLite → 数据以旧库回补；旧制品保留 ≥1 年；迁移期禁破坏性 schema 变更。
- **灰度**：日常修订号可全量；重大/破坏性版本先发 pre-release/beta，观察 1–2 天无 P0 再转正式；CHANGELOG 顶部加 BREAKING + 迁移步骤。
- **合规**：当前 Github Releases 分发二进制无商店/备案；若启动云托管，大陆服务需 ICP + 隐私政策 + 多租户隔离前置。

---

## 8. 阶段复盘卡与项目档案

**阶段复盘卡（研判阶段 → M1）**

- 本阶段完成度：100%（文档通读 + 代码核对 + 四成员研判 + Roadmap 落盘）
- 阻塞问题：无；6 项待裁决不阻塞 M1，但 D-4/D-5 影响 M2 排期精度
- 下阶段计划：M1 纯文档止血 + 工作台发布验收；建议先处理 P0-3/P2-D1~D5（零代码风险）

**项目档案**

- 项目名称与定位：Matea — 面向小型团队与个人的 AI 协同工作台（从 Gitea AI 工作流网关演进）
- 平台选型：Web 工作台（Vue 3 + `go:embed` 管理面）+ 单二进制自部署（执行面）；不选 App/小程序/鸿蒙/桌面端
- 技术栈：Go 1.26.3 标准库 net/http + SQLite（modernc.org/sqlite）+ Vue 3/Element Plus；LLM OpenAI 兼容 + Anthropic；Hub 后端 builtin/hub-opencode/hub-hermes
- 当前阶段：M1 前夜（工作台分支 `feat/mission-workbench` 已落地未发布）
- 已完成产出：本 Roadmap.md；现行架构 ARCHITECTURE.md；git_sync 信任模型 HUB-BACKENDS.md
- 下一步计划：M1 文档止血 + 工作台发布验收 → M2 达成 ARCH:530
- 架构决策摘要：内核零 Web 框架耦合是换底座前的唯一硬约束；旧 Assign 入口判「待删除」非兼容层；云托管暂不立项
- 里程碑时间线：M1（本期）→ M2（P1 判据）→ M3（删旧入口）→ M4/M5 → M6 远景
- 技术债务清单：`force=true` 开口、store 状态无条件 UPDATE、mcp 文档口径漂移、版本号示例陈旧、i18n 抽取对象落在待删除路径

---

## 9. 维护方式

1. 完成一项把 `- [ ]` 改为 `- [x]`，末尾补 `✅ 完成于 YYYY-MM-DD`。
2. 新增需求记入对应级别并标来源；默认进下一个里程碑，仅 P0 闭环缺失/合规问题可插入 M1/M2；影响工期须 V先生确认。
3. 待裁决事项确认后，在 D-x 行补「✅ 已裁决 YYYY-MM-DD：结论」，并把相关条目从远景移到对应里程碑。
4. 累计偏差 > 30% 时重排全部里程碑。
5. **下次回来核对**：M1 完成后回来核对 P0-1 验收数据（纯文档 Mission 10/10、状态迁移 409）与 D-1~D-5 裁决；M2 前回来做一次双仓 E2E 复盘。
