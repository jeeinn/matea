> 状态：已归档。现行架构见 [ARCHITECTURE.md](../ARCHITECTURE.md)。

# Design: Matea 工作台演进——跨仓 Mission、通用编排与 Laravel Go 底座评估

> 日期：2026-12-10  
> 状态：阶段 0 核心决策已定稿（S0-Code 实施中；部分细项保留开放对比）  
> 范围：产品定位升维（工作台中心化 + VCS 可插拔）、跨仓 Mission 与文档真相、通用自定义 Agent 与可嵌套专家团编排、项目级记忆存储与共享版图、Dash 监控卡片、Laravel Go 底层架构替换评估  
> 关联现状文档：[ARCHITECTURE.md](../ARCHITECTURE.md) · [AGENTS.md](../AGENTS.md) · [HUB-BACKENDS.md](../HUB-BACKENDS.md) · [TASKS.md](../TASKS.md) · 历史平台决策：[20260714-coding-gateway-multi-vcs.md](20260714-coding-gateway-multi-vcs.md)

---

## 0. TL;DR 与产品定位升维

### 0.1 一句话定位变化

| 维度 | 当前现状（v2 / Phase 2.6） | 演进目标（v3 工作台方向） |
|------|----------------------------|---------------------------|
| **产品中心** | Gitea AI 工作流网关（Assign/@ 触发 → 单仓 Issue/PR 闭环） | **以 Matea 自身为中心的 AI 协同工作台**；Gitea 退居为可插拔的 Git 托管提供方（`VCSProvider`），后续可扩展 GitHub / Gitee / GitLab |
| **任务真相** | `WorkflowContext` / `AgentSession` / `memories` 均以 `(repo, issue_id)` 为键 | 引入独立于外部 Git 平台的 **Mission** 作为上层任务真相，支持跨多仓（如前后端联合开发）以及无代码仓的知识/内容型任务 |
| **文档载体** | 依赖 Gitea Issue 正文与评论流 | Mission 内置结构化、版本化文档与附件空间（承接真实 PM / 架构师 / 调研员的活文档），Git 归档与外部 Issue 降级为可选联动 |
| **记忆共享** | `memories` 表仅存单仓单 Issue 扁平 KV（`analysis_summary` / `review_summary`），跨任务难沉淀 | 建立 **L1 工作记忆 → L2 Mission 文档总线 → L3 Project 共享记忆 Wiki → L4 角色/个人经验** 四层体系，沉淀架构事实、构建产物、需求变更、功能新增与测试流程 |
| **编排能力** | 闭集 `role`（`analyze \| coder \| review`）单步触发 | **通用可组合节点工作流**：初期主攻研发流（架构 → 需求 → 研发 → QA → 审查），同时支持自定义各类 Agent（市场调研员、PPT 撰写专家等），流程节点可挂载**单 Agent** 或 **专家团（Swarm）** |
| **Dash 形态** | 运维计数面板（`Dashboard.vue`）+ 单 Issue 排障页（`WorkflowDetail.vue`） | **Mission 监控卡片指挥台**：按阶段/状态实时监测 Mission 进展、分仓/产物交付与人工审批门禁 |
| **执行内核** | `builtin`（AgentLoop + 沙箱）与 `hub-opencode` / `hub-hermes` + `git_sync` | **完全保留并复用**：现有执行内核保持纯 Go 框架无关，上层 Web/队列/持久工作流底座评估迁移至 **Laravel Go** |

### 0.2 与原「Gitea 优先」归档决策的演进关系

在 [20260714-coding-gateway-multi-vcs.md](20260714-coding-gateway-multi-vcs.md) 中，项目曾冻结「深度做好 Gitea、暂不抽多平台 Host SPI」。该结论在「依附 Gitea 做网关」的定位下是合理的——因为彼时深度绑定了 Gitea 特有的 Admin 自动建 bot 用户、协作者供给与 Assign 触发链路。

当定位升维为 **Matea 作为独立工作台** 后，前提条件发生变化：
1. 任务入口与真相转移到 Matea 内部（Mission + Dash），不再要求第三方 Git 平台具备与 Gitea 对等的 Admin 建号与 Assign 状态机能力。
2. 外部 Git 平台仅需提供**最小公共 VCS 契约**（仓库列表/元数据、分支/Commit 读取、PR 创建与 Diff 查询、DeployKey 签发、可选 Webhook），抽象成本大幅降低。
3. Gitea 仍作为首个内置完整实现的 `VCSProvider`（且 100% 兼容存量单仓 Assign 链路），GitHub / Gitee / GitLab 作为后续按需插件化接入的提供方。

### 0.3 兼容边界（不推翻 v2）

- **单仓 Assign 三件套继续可用**：现有 `internal/workflow`、`WorkflowContext`、`AgentSession`、L1/L2/L3 门禁与全部集成测试保持不变；Mission 作为上层可选编排层叠加，不强迫老用户迁移。
- **执行层资产 100% 复用**：`internal/agent`（AgentLoop + ToolBox + MCP + Skills）、`internal/agents`（builtin + `hub-opencode` / `hub-hermes` + `git_sync` 四要素校验）、`internal/sandbox`、`internal/llm` 均为核心壁垒，在所有演进方案中均直接复用。

---

## 1. 现状盘点与痛点分析

基于对当前代码库的盘点，单仓网关架构在面对「跨仓联合研发」和「多角色团队协作」时存在五层结构性瓶颈：

| 层次 | 代码现状 | 导致的痛点 |
|------|----------|------------|
| **身份键** | `internal/store/sqlite.go` 中 `workflow_contexts`（`UNIQUE(repo, issue_id)`）、`agent_sessions`、`memories`（`UNIQUE(repo, issue_id, key)`）及 `tasks` 全部绑定单仓 `(repo, issue_id)` | 前后端两个仓库（如 `fe-app`、`be-api`）无法共享同一个任务真相与生命周期 |
| **上下文总线** | `internal/dispatcher/task_context.go` 仅打包单仓的 Issue/PR 与最近评论历史；`internal/store/memory.go` 的跨任务记忆也按单仓隔离 | 分析师/架构师在读前端仓时看不到后端 OpenAPI/Proto 契约与调用方，无法跨仓判断根因或影响面 |
| **Workspace 与写回** | `internal/agents/write_workspace.go` 与 `git_sync` 均为单 clone、单草稿分支、单 PR；`internal/dispatcher/executor.go` 的 `writeBackToGitea` 默认所有任务结果都写回 Gitea 评论/PR | 无法一次需求拆成多仓协同改代码；更无法支撑「尚未建 Issue 的前期架构设计」或「纯文档/调研/PPT 产出」类非代码任务 |
| **Agent 与团队模型** | `internal/store/workflow.go` 定义 `role` 为闭集三件套（`analyze \| coder \| review`）；`Agent.Repos` 仅表示「允许接入哪些仓」，缺少「团队席位」「节点编排」与非代码能力扩展 | 有多个 Agent 账号，但无法组建跨角色团队（研发流 / 专家团），也无法配置市场调研员、PPT 撰写专家等通用角色 |
| **前端视图** | `web/src/views/Dashboard.vue` 仅为 4 个统计卡片 + 最近任务表 + Agent 列表 + 健康面板；`web/src/views/WorkflowDetail.vue` 需手动输入单个 `repo + issue` 查排障详情 | 缺少全局视角监测任务阶段、阻塞门禁、分仓进度与多角色交接时间线 |

**核心结论**：痛点不是「缺少更多 Gitea Bot 账号」，而是缺少 **VCSProvider（可插拔代码托管） + Project（业务边界） + Team/Workflow（可组合节点编排） + Mission（独立任务与文档真相）** 的上层架构。

---

## 2. 核心架构原则与讨论合理性复盘

本次讨论确立的四条核心架构主张与设计补充如下：

### 2.1 Dash 定位为 Mission 监控卡片面板
- **合理性**：直击当前首页缺乏全局任务视角的痛点。
- **职责边界**：Dash 聚焦 **「监测卡片（阶段/状态/阻塞点）+ 快速新建 Mission + 点击下钻」**，不做重型拖拽配置器；Project、Team、Agent、VCS 集成的配置放到独立二级页面，保持首页信息密度可控。
- **单卡展示要素**：Mission 标题与编号、所属 Project、使用的 Team/模板、当前所在节点与状态（运行中 / 待人工确认 / 阻塞 / 已完成）、分仓 `work_items` 或交付产物徽章（如 `fe-app: PR #12`、`be-api: running`、`市场调研报告 v2`）、当前活跃 Agent / 专家团。

### 2.2 Mission 独立建立，承接真实需求文档与非代码产物
- **合理性**：极其关键的解耦决策。
  - **为什么 Gitea Issue 不适合作为唯一载体**：（1）单仓归属导致跨仓需求语义割裂；（2）真实 PM 的 PRD（结构化章节、多轮修订、原型图/PDF）或架构师的契约方案塞进 Issue Body 与长评论流中会迅速淹没；（3）未定型需求过早在代码仓建 Issue 会制造噪音。
  - **允许无代码仓项目**：当 Mission 独立于 Git 平台后，`Project.repos` 可为空数组 `[]`，天然解锁市场调研、PPT 制作、数据分析、方案撰写等非研发场景。
- **必须配套的底层改造（写回分流）**：
  - 将 `internal/dispatcher/executor.go` 的单向 `writeBackToGitea` 升级为 **OutputSink / 写回分流器**：代码类节点写回对应 `VCSProvider`（PR / Review 评论）；前期分析/架构/调研/PPT 节点写回 `MissionDocument` 或附件存储，并推送 Mission 状态变更与可选通知。
- **长文档上下文治理**：避免把数万字 PRD 全量塞进每次 LLM 调用；采用「文档摘要注入 + Agent 只读工具按需检索 `mission_documents`」。

### 2.3 新建 Mission 时人工选择 Project 与 Team，并固化快照
- **合理性**：心智模型清晰、边界可控，避免全自动盲配误伤多仓。
- **建单流程**：输入标题与初始材料（直接填写/上传 PRD，或指定首节点由架构师/调研员起草）→ 选择 Project → 从该 Project 绑定的 Team 列表中人工选择 Team（默认预选 default Team）→ 可选覆写参数（如关联外部 Issue 或指定初始难度）→ 创建并启动。
- **防御设计——`team_snapshot`**：Mission 启动瞬间，必须将所选 Team 的流程节点定义、绑定 Agent、专家团成员与门禁规则拍成不可变快照存入 Mission。后续管理员修改 Team 模板时，不会导致在途 Mission 行为漂移或状态错乱。

### 2.4 Project 与 Team 提前配置对应关系（多对多 + 默认项 + 席位映射）
- **合理性**：提前绑定能在配置期完成「仓库权限与技术栈对齐校验」，减少新建 Mission 时的误选。
- **为何必须是多对多而非 1:1**：
  - 同一个多仓 Project（如「商城系统 = `fe-app` + `be-api`」）往往同时需要多个 Team：大需求走「全栈研发流 Team」、紧急线上问题走「轻量快修 Team」、复杂排障走「专家团 Swarm Team」。
  - 同一个通用 Team（如「安全审查专家团」「市场调研与 PPT 制作流」）也可能复用于多个 Project。
- **落法**：通过 `project_teams` 多对多关联表记录 `is_default` 以及**席位/节点 → 仓库绑定覆写**（例如将研发流中的 `fe-coder` 绑定到 `fe-app`，`be-coder` 绑定到 `be-api`）。

---

## 3. 领域模型设计

### 3.1 总体架构与实体关系

```mermaid
erDiagram
    VCS_PROVIDER ||--o{ PROJECT_REPO : "hosts"
    PROJECT ||--o{ PROJECT_REPO : "contains 0..N"
    PROJECT ||--o{ PROJECT_TEAM : "binds"
    TEAM ||--o{ PROJECT_TEAM : "available_for"
    TEAM ||--o{ WORKFLOW_NODE : "defines"
    AGENT ||--o{ WORKFLOW_NODE : "assigned_as_single"
    SWARM_GROUP ||--o{ WORKFLOW_NODE : "mounted_as_swarm"
    AGENT }o--o{ SWARM_GROUP : "member_of"
    PROJECT ||--o{ MISSION : "owns"
    TEAM ||--o{ MISSION : "template_source"
    MISSION ||--o{ MISSION_DOCUMENT : "produces"
    MISSION ||--o{ MISSION_NODE_RUN : "executes"
    MISSION ||--o{ MISSION_WORK_ITEM : "splits_to"
    MISSION_WORK_ITEM ||--o{ TASK : "dispatches"
```

### 3.2 核心实体定义

#### 1) `VCSProvider`（可插拔 Git 托管提供方）
将 Gitea 从全局硬编码单例抽象为可配置提供方实例，支持同时接入多个 Git 托管实例（初期内置 `gitea`，后续扩展 `github` / `gitee` / `gitlab`）：
- `id`, `name`, `driver`（`gitea` | `github` | `gitee` | `gitlab`）
- `base_url`, `auth_config`（加密凭据：Token / App Key / Webhook Secret）
- `capabilities`（如是否支持 `deploy_key`、`auto_provision_user`、`draft_pr`）
- **最小公共契约（Go Interface 草案）**：
  - `ListRepos` / `GetRepo` / `GetDefaultBranch`
  - `GetTree` / `ReadFile` / `CompareDiff`（跨仓只读判断）
  - `CreatePR` / `UpdatePR` / `GetPRDiff` / `PostComment`（写回与审查）
  - `IssueDeployKey` / `RevokeDeployKey`（服务 `git_sync` 信任模型；不支持 DeployKey 的平台可降级为 Scoped Token 策略）
  - `ParseWebhook`（可选：用于外部事件触发或 PR 状态回流）

#### 2) `Project`（业务 / 产品边界）
- `id`, `name`, `slug`, `description`, `kind`（`software` | `general`）
- `repos[]`（关联 `project_repos`，可为 0 个、1 个或多个；每个元素含 `vcs_provider_id`, `repo_full_name`, `role_tag` 如 `frontend` / `backend` / `proto` / `docs`, `is_primary`）
- `repo_links[]`（仓间契约关系：`api_contract` / `shared_proto` / `owns_ui` / `spec_archive`）
- `spec_archive_config`（可选：里程碑归档到的目标文档仓与路径）
- `default_policy`（Mission 级门禁策略预设）

#### 3) `Agent`（从代码三闭集泛化为通用可自定义智能体）
保留现有代码执行内核的稳定性，同时支持市场调研员、PPT 撰写专家等通用角色：
- **底层执行能力族（`execution_mode`）**：
  - 代码能力族（兼容现有 Runner 闭集）：`code_analyze` | `code_write` | `code_review`
  - 通用能力族（新增）：`doc_author`（长文/PRD/方案/大纲撰写）、`researcher`（检索/MCP/多源资料综合）、`artifact_maker`（生成 PPT/图表/CSV/HTML 等结构化产物）、`coordinator`（难度评估/任务拆解/专家团汇总）
- **可自定义装配字段**：
  - `persona`（自由命名角色，如 `architect`、`fe-coder`、`qa`、`market-researcher`、`ppt-expert`）
  - `system_prompt` + `output_schema`（期望输出结构：Markdown 文档、JSON 拆解清单、文件产物或代码变更）
  - `backend`（`builtin` | `hub-opencode` | `hub-hermes`）
  - `tool_pack` + `mcp_servers[]` + `skills[]`（例如：市场调研员挂 WebSearch/爬取 MCP；PPT 撰写专家挂 PPTX/MarP/Slidev 生成 Skill；代码研发挂沙箱读写工具包）
  - `vcs_identity`（**改为可选**：仅需要以独立账号向 Gitea/GitHub 写评论/提 PR 的代码类 Agent 才需绑定，非代码 Agent 无需任何 Gitea 账号）

#### 4) `Team` / `WorkflowTemplate` 与可嵌套节点模型
将「团队」与「工作流编排」统一为模板对象：
- `id`, `name`, `description`, `category`（`rd_pipeline` | `bugfix` | `research` | `content` | `custom`）
- `mode`：`workflow`（有序/DAG 节点流，每个节点可单 Agent 或嵌专家团）或 `pure_swarm`（单阶段全局专家团，按难度动态组队）
- **`nodes[]`（流程节点定义）**支持三种原语：
  1. **`single_agent` 节点**：绑定 1 个 Agent 实例（如架构师、需求分析师、PPT 撰写专家），配置输入文档类型与产出文档类型。
  2. **`swarm_group` 节点（专家团节点）**：挂载一个专家团配置：
     - `triage_agent_id`（可选：负责评估本节点任务难度 `S / M / L / XL` 与子任务拆解）
     - `roster[]`（候选专家池，如 `[竞品分析员, 行业数据员, 用户洞察员]` 或 `[fe-coder, be-coder, dba]`）
     - `staffing_rules`（难度 → 自动启用席位组合，以及是否需要人工确认组队名单）
     - `aggregator_agent_id`（负责把专家团成员的并行产出汇聚成单一交接物交给下一个流程节点）
  3. **`human_gate` 节点（人工审批/确认门禁）**：流程运行到此自动暂停（`waiting_approval`），人类在 Dash 卡片上审阅上一节点产物后选择「通过并继续」「编辑文档后继续」或「打回至指定节点重做」。

```mermaid
flowchart LR
    StartNode(["Mission 启动"])
    N1["节点 1: 单 Agent<br/>（架构师 / 市场策划）"]
    G1{"节点 2: 人工门禁<br/>Dash 审阅确认"}
    subgraph N3 ["节点 3: 专家团 Swarm 节点"]
        Triage["难度评估与任务拆解"]
        E1["专家 A（如 fe-coder / 竞品调研员）"]
        E2["专家 B（如 be-coder / 数据分析员）"]
        E3["专家 C（如 qa / 用户洞察员）"]
        Agg["汇总收敛产出"]
        Triage --> E1
        Triage --> E2
        Triage --> E3
        E1 --> Agg
        E2 --> Agg
        E3 --> Agg
    end
    N4["节点 4: 单 Agent<br/>（Review / PPT 撰写专家）"]
    DoneNode(["Mission 完成"])

    StartNode --> N1
    N1 --> G1
    G1 -->|"通过"| N3
    G1 -->|"打回修改"| N1
    N3 --> N4
    N4 --> DoneNode
```

#### 5) `Mission`、`MissionDocument` 与 `WorkItem`
- **`Mission`（独立跨仓/通用任务真相）**：
  - `id`, `title`, `project_id`, `team_id`, `team_snapshot`（JSON 快照）
  - `status`：`draft` | `running` | `waiting_approval` | `blocked` | `completed` | `failed` | `canceled`
  - `current_node_key`, `difficulty`（`S` | `M` | `L` | `XL` | 空）
  - `external_anchor`（可选：绑定的外部 VCS Issue 引用，如 `gitea:owner/repo#42`）
- **`MissionDocument`（活文档与附件总线）**：
  - `id`, `mission_id`, `doc_type`（`prd` | `architecture` | `contract` | `research_report` | `outline` | `acceptance` | `artifact`）
  - `title`, `content_md`, `artifact_path`（对象/本地存储路径，用于原型图、PPTX、PDF 等二进制产物）
  - `version`, `is_active`, `author_type`（`human` | `agent`）, `author_id`
- **`MissionWorkItem`（代码场景的分仓交付单元）**：
  - 当某个研发节点需要改多个仓库时，为每个目标仓创建一条 `work_item`：`mission_id`, `node_run_id`, `vcs_provider_id`, `repo`, `intent`, `assigned_agent_id`, `task_id`（指向现有 `store.Task`）, `pr_number`, `pr_url`, `status`。

### 3.3 Mission 生命周期状态机

```mermaid
stateDiagram-v2
    [*] --> draft : 在 Dash 创建 Mission
    draft --> running : 启动执行（固化 team_snapshot）
    running --> waiting_approval : 到达 Human Gate / 需确认组队
    waiting_approval --> running : 人类批准继续 / 打回重跑某节点
    running --> blocked : 节点执行失败 / 门禁拦截 / 外部冲突
    blocked --> running : 人类介入修复或重试节点
    running --> completed : 全部节点完成且验收通过
    waiting_approval --> canceled : 人类取消
    blocked --> canceled : 人类取消
    draft --> canceled : 废弃草稿
```

---

## 4. 编排模式与典型场景走查

借助「Pipeline 节点可嵌套单 Agent / Swarm 专家团 / 人工门禁」的统一原语，系统既能扎实落好初期的软件研发流，又能零改引擎地扩展到非研发业务流。

### 场景 A（初期主线）：跨仓软件研发流（前后端联合需求）

1. **创建 Mission**：PM 在 Dash 选择 Project「电商核心（`fe-app` + `be-api` + `proto`）」，选择绑定好的「标准全栈研发流」Team，上传或粘贴 PRD 文档（存入 `mission_documents[type=prd]`）。
2. **节点 1 — 架构师（单 Agent，跨仓只读）**：只读拉取 `proto` / `be-api` / `fe-app` 目录树与关键接口文件，结合 PRD 产出 `architecture` 与 `contract` 文档（明确接口变更清单与需改动的仓库）。
3. **节点 2 — 契约审批（Human Gate）**：Dash 卡片高亮「待确认」，人类架构师/PM 在工作台审阅并可在线微调契约文档，点击放行。
4. **节点 3 — 需求拆解（单 Agent，分析师）**：读取定稿 PRD + 契约，生成结构化分仓 `work_items`（`be-api` 子任务、`fe-app` 子任务）与验收清单 `acceptance`。
5. **节点 4 — 研发实现（专家团 Swarm 节点，并行写仓）**：按 `project_teams` 的席位-仓库映射，并行触发 `be-coder`（改 `be-api`）与 `fe-coder`（改 `fe-app`）。每个 `work_item` 派发标准单仓 `store.Task`，**完全复用现有 builtin / `hub-opencode` / `hub-hermes` + `git_sync` 四要素校验**，分别在各仓创建 PR。
6. **节点 5 — QA 联调验证（单 Agent）**：读取 `acceptance` 与各分仓 PR Diff，在沙箱中运行 Project 配置的契约测试/回归命令，产出测试报告文档。
7. **节点 6 — 代码审查（单 Agent 或审查专家团）**：汇总跨仓 PR 变更一致性（例如检查前端字段名是否与后端新增响应字段对齐），写回各仓 PR Review 评论。
8. **完成**：Dash 卡片标记 `completed`，集中列出所有分仓 PR 链接、文档版本与执行时间线。

### 场景 B（通用扩展）：非研发任务流（市场调研 + PPT 生成）

1. **创建 Mission**：运营/产品在 Dash 选择纯知识 Project「Q1 竞品与市场分析（`repos=[]`）」，选择「调研到汇报流」Team，输入调研主题与目标受众。
2. **节点 1 — 市场调研专家团（Swarm 节点）**：
   - Triage Agent 评估主题广度（例如判定难度 `L`），自动启用 3 位自定义专家：`竞品功能调研员`（挂 Web/文档检索 MCP）、`定价与商业模式分析员`、`行业趋势总结员`；
   - 三位专家并行工作后由汇总 Agent 整合生成 `research_report` 文档。
3. **节点 2 — 调研与 PPT 大纲确认（Human Gate）**：人类在 Dash 在线查看调研结论、增删要点后放行。
4. **节点 3 — PPT 撰写专家（单 Agent，挂 PPTX 生成 Skill）**：读取定稿调研报告与大纲，生成结构化幻灯片并产出 `.pptx` 附件存入存储层，在 Dash 卡片上直接提供预览/下载。

---

## 5. 记忆存储与共享版图（Project Shared Memory）

现有 `internal/store/memory.go` 仅支持单仓单 Issue 的扁平 KV（如 `analysis_summary` / `review_summary`），任务结束后无法跨 Mission 沉淀为项目长期认知。本节定义适配多仓与通用工作台的完整记忆版图。

### 5.1 2026 前沿 Agent Memory 架构共识

综合 2026 年主流工程实践（Markdown-first / LLM Wiki、Letta 分层与 Sleeptime 整理、Mem0 v3 移除重型图库回归 BM25+实体链接、Zep/Graphiti 时态有效性），面向工作台的共享记忆应坚持四条原则：

1. **Markdown 活文档为主真相，人类可读可改**：避免纯向量黑盒导致「记忆投毒但无法排查」，所有项目共享记忆必须以结构化 Markdown 形式呈现，人类可在 Dash 直接审阅、修订与置顶。
2. **零重型图库/独立向量库起步**：以 **SQLite FTS5（支持中文分词/bigram）+ 标签/实体匹配 + 时态与置信度加权** 为默认检索底座，按需可选叠加 Embedding 做 RRF 融合排序，保持 Matea 轻量部署基因。
3. **后台异步整理，禁止业务 Agent 并发乱写**：借鉴 Sleeptime Agent 思路，业务 Agent 不直接改写项目共享记忆，而是通过后台 `MemoryConsolidator` 在 Mission 里程碑统一蒸馏、合并与去重。
4. **时态替代链 + 可逆降权（而非物理删除）**：针对「需求变更推翻旧事实」的场景，记录 `valid_from / valid_to / superseded_by` 与 `stale` 状态，默认检索只看现行事实，排查历史原因时仍可追溯。

### 5.2 四层记忆作用域架构

```mermaid
flowchart TB
    L1["L1 Working Memory（短期工作记忆）<br/>单次节点 / AgentSession 对话、工具输出与草稿<br/>节点或会话结束即归档"]
    L2["L2 Mission Memory（任务级共享总线）<br/>MissionDocument: PRD / 架构 / 契约 / 调研报告<br/>同 Mission 内跨节点与专家团实时共享"]
    L3["L3 Project Shared Memory（项目级长期共享记忆）<br/>结构化 Markdown 活文档 + FTS5 索引 + 时态替代链<br/>跨 Mission 持续沉淀（核心版图）"]
    L4["L4 Agent & Personal Memory（角色经验与个人跨端记忆）<br/>角色通用方法论（如 PPT 规范）或本地个人记忆（如 omem）<br/>与业务项目机密严格隔离"]

    L1 -->|"节点产出写回"| L2
    L2 -->|"Mission 完成触发异步 Consolidator 蒸馏"| L3
    L3 -->|"L0 常驻摘要 + L1 按需检索注入"| L1
    L4 -.->|"按 Agent/Persona 注入通用经验"| L1
```

### 5.3 Project Shared Memory 的四类认知分区

每个 `Project` 拥有独立的「项目记忆 Wiki（Project Knowledge Space）」，按认知类型划分 4 个分区，分别承载不同生命周期的知识：

| 分区（`tier`） | 沉淀内容 | 生命周期与演化策略 | 注入 / 检索方式 |
|----------------|----------|--------------------|-----------------|
| **`core`（语义与架构事实）** | 项目总览、多仓契约关系、核心功能清单、领域术语、重要架构决策（ADR） | **不随时间衰减**；需求变更时通过 `supersedes` 替代旧版本，保留完整演进链 | L0 自动注入极简摘要与目录索引；详情按需检索 |
| **`procedural`（过程与操作规范）** | **测试流程**、构建/启动命令、环境依赖、沙箱踩坑指南、代码审查红线、汇报/PPT 风格规范 | **长期有效**；持续补充新发现的构建/测试坑点，长期未命中时进入过期复核 | **L0 按角色常驻注入**（如 coder/qa 自动携带构建与测试流程） |
| **`episodic`（情景与变更轨）** | **需求变更记录、功能新增摘要**、历史 Mission 结论与关联 PR、Bug 根因复盘 | **带时间线与热度衰减**；近期高频召回，历史条目定期压缩为阶段里程碑摘要 | **L1 按需检索**（定位历史原因或复用相似改动时拉取） |
| **`artifacts`（构建产物与资料索引）** | **构建产物元信息**（版本号、构建参数、产物路径、测试验收状态）、历史调研报告与 PPT 模板/成品索引 | 仅存结构化元数据与摘要，大文件本体落统一 File Storage（Local / S3） | **L1 按需检索**，Dash 可直接预览与下载复用 |

### 5.4 读写与腐化治理流水线

```mermaid
flowchart LR
    MissionDone["Mission 完成 / 里程碑达成"]
    Cand["收集产物与证据<br/>（定稿 PRD / 契约 / PR Diff / 测试报告 / 构建产物）"]
    Cons["异步 MemoryConsolidator<br/>检索既有记忆 → 输出 ADD / SUPERSEDE / MERGE 变更集"]
    Gate{"项目策略:<br/>需人工审核?"}
    Human["Dash 待审变更队列<br/>（人类一键批准 / 修改 / 驳回）"]
    Store["写入 project_memories<br/>+ 同步 FTS5 索引 + 更新替代链"]
    Lint["周期性 Staleness Lint<br/>核对 source_refs 代码锚点 → 标 stale 告警"]

    MissionDone --> Cand
    Cand --> Cons
    Cons --> Gate
    Gate -->|"高敏感项目"| Human
    Human -->|"批准（confidence=0.9）"| Store
    Gate -->|"低风险自动入库（confidence<=0.8）"| Store
    Store --> Lint
```

1. **写入治理（防并发踩踏与防幻觉投毒）**：
   - 专家团并行执行期间仅产出 L2 `MissionDocument` 或轻量候选备注，不直接改写 L3。
   - Mission 结束或 PR 合并后由队列触发 `MemoryConsolidator` 异步蒸馏；自动入库条目 `confidence` 封顶 `0.80`，仅经人类在 Dash 审阅确认后提升至 `0.90`（`pinned` 条目禁止自动覆写）。
2. **读取治理（L0/L1 两级渐进式加载，防 Context 爆炸）**：
   - **L0 自动注入（预算严格控制在 1K–2K tokens）**：项目核心地图（`core` 索引摘要）+ 匹配当前 Agent 角色/能力族的 `procedural` 规范（如研发/QA 必读构建与测试流程）。
   - **L1 只读工具按需检索**：向内置 AgentLoop 与外部 Hub 统一暴露 `project_memory_search(query, tier, repo)`、`project_memory_read(page_key)`、`project_memory_history(page_key)`，由 Agent 按需拉取细节与历史版本。
3. **腐化治理（`Staleness Lint` 与可逆降权）**：
   - 代码类记忆可记录 `source_refs`（如 `be-api:internal/auth/jwt.go`）；后台定期校验引用路径是否存在或已大幅重构，失效时标为 `stale`（检索降权 ×0.5 并在 Dash 标黄提示复核），绝不静默硬删。

### 5.5 与个人记忆工具（如 `omem`）的分工与设计借鉴

- **边界分工（避免重复造轮子）**：
  - `omem` 定位为 **L4 个人跨客户端私有记忆层**（本地 Git-native、无数据库、聚合 Claude Code/Cursor 等 9 端个人会话）；
  - Matea `Project Shared Memory` 定位为 **L3 团队/项目级服务端共享记忆层**（面向多 Agent 并发、多仓 Project 边界、与 Mission/Build/Test 产物强绑定）。
  - 两者互补：Matea 后期可通过只读 MCP 将指定 `Project` 的共享记忆暴露给开发者本地 IDE，而不混入个人私有记忆。
- **可直接从 `omem` 复用到 Matea 的成熟工程哲学**：
  - **活文档 `page_key / topic` 覆盖写 + 写前快照**：架构事实与测试流程按主题原地演进，减少碎片堆积；
  - **单一 `confidence` 信任标尺 + 证据锚定**：不设易漂移的 `verified` 布尔位，自动蒸馏条目严格封顶，人类在 Dash 过目确认才升级；
  - **可逆遗忘（`stale` 降权）与 `as_of` 只读历史视角**：需求变更后旧规范降权而非销毁，随时可回溯历史时点的项目约定。

---

## 6. 关键架构取舍与待拍板项（开放对比）

以下七项关键取舍暂保持开放决策态，文档并列给出各方案利弊与当前推荐项，供后续评审拍板：

### 6.1 需求文档与产物存储方案

| 方案 | 做法 | 优点 | 缺点 | 推荐度 |
|------|------|------|------|--------|
| **方案 A：Matea 内置版本化存储为主 + 可选 Git 里程碑归档** | SQLite/DB 存 `mission_documents`（含版本号与 Diff），大附件存本地 `data/missions/` 或 S3；当审批通过/Mission 完成时，可选把定稿 Markdown commit 到 Project 指定的 `spec_repo` 或主仓 `docs/missions/` | 延续零外部依赖优势；工作台直接在线编辑/版本化/审批；不污染业务仓日常提交；又能兼顾代码库长期沉淀与审计 | 需维护一份可选的归档同步任务 | **推荐** |
| **方案 B：纯 Matea 内置存储（完全不写 Git）** | 所有文档、附件仅存 Matea DB + 文件存储，支持导出 Markdown/ZIP | 实现最简单，完全解耦 VCS | 文档脱离代码仓，无法通过代码库搜索历史架构决策 | 备选（P0 可先从此起步） |
| **方案 C：全部存专用 Git Docs 仓** | 每次编辑文档都走 Git commit/branch | 天然 Git 版本控制 | 编辑延迟高、大附件（原型/PPTX）体验差、强绑定 Git 托管基础设施 | 不推荐 |

### 6.2 代码场景下 VCS（Gitea/GitHub）的交付形态

| 方案 | 做法 | 优点 | 缺点 | 推荐度 |
|------|------|------|------|--------|
| **方案 A：仅建分仓 PR + 可选主仓汇总 Issue** | 默认只在有代码改动的子仓创建 PR（PR 描述回链 Matea Mission URL）；如团队需要，可在 Project 开关中开启「创建 Mission 时同步在主仓建汇总 Issue」 | 不制造垃圾 Issue，保留「Matea 是需求真相、VCS 是代码交付面」的清晰边界 | 习惯只在 Gitea 看板看任务的人需要看主仓汇总 Issue 或切换 Dash | **推荐** |
| **方案 B：主仓汇总 Issue + 每子仓镜像 Issue + PR** | 拆出多少 `work_items` 就在对应子仓同步建多少追踪 Issue | 完全兼容重度依赖 VCS Issue 统计工时的团队 | 多仓同步状态复杂，容易出现 Issue 与 Mission 状态漂移 | 备选（按 Project 策略可选） |

### 6.3 触发入口形态

| 方案 | 做法 | 说明 | 推荐度 |
|------|------|------|--------|
| **方案 A：工作台独立建 Mission 为主 + 外部 VCS 事件导入/升级为辅** | 新需求直接在 Matea Dash 建 Mission；同时保留单仓 Assign v2 链路，并支持在 Dash 一键将已有外部 Issue 导入/升级为 Mission | 兼顾工作台中心化愿景与存量习惯 | **推荐** |
| **方案 B：彻底废除外部 Webhook 触发，仅工作台建单** | 所有任务必须从 Dash 发起 | 架构最干净 | 过渡期对现有 Gitea 用户不友好 |

### 6.4 Agent 角色抽象策略

| 方案 | 做法 | 说明 | 推荐度 |
|------|------|------|--------|
| **方案 A：执行能力族（有限内核枚举）+ 自由自定义 Persona / ToolPack / Skills** | 内核执行器按少量能力族分发（代码只读/代码写/代码审/文档撰写/工具调研/产物生成），业务角色完全由用户自定义 | 既支持市场调研员、PPT 专家等无限扩展，又避免执行内核与权限模型失控 | **推荐** |
| **方案 B：彻底移除执行角色概念，一切退化为通用 AgentLoop** | 所有 Agent 统一走无差别 Loop | 概念极简 | 容易模糊「只读调研」与「签发 DeployKey 推分支」的安全边界，破坏现有 `git_sync` 与门禁校验 |

### 6.5 专家团（Swarm）自动组队激进程度

| 方案 | 做法 | 推荐度 |
|------|------|--------|
| **方案 A：默认半自动（评估难度 + 推荐席位 → 人工一键确认开跑），并支持按 Project/节点策略放开全自动** | 高风险多仓写代码默认人审组队；低风险只读调研/S 级任务可配置自动放行 | **推荐** |
| **方案 B：仅推荐，始终人工确认** | 最安全但高频小任务摩擦略高 | 备选 |
| **方案 C：完全全自动组队开跑** | 无人值守效率最高，但 Token 成本和误改多仓风险高 | 不推荐作为默认值 |

### 6.6 跨任务 Memory 与 Hub Backend（OpenCode / Hermes）边界

| 方案 | 做法 | 推荐度 |
|------|------|--------|
| **方案 A：结构化共享真相（`MissionDocument` / `Project Shared Memory`）由 Matea 持有；Hub 仅保留其内部会话工作记忆** | 便于 Dash 可视化、人工编辑、门禁判定与跨不同后端（builtin + OpenCode + Hermes 混编同一个 Team）交接；换模型/换 Hub 记忆零丢失 | **推荐** |
| **方案 B：将跨仓记忆主要委托给 Hermes / OpenCode 外部 Memory** | 减少 Matea 侧存储，但会把工作台锁死在特定 Hub 后端，且人类无法在 Dash 审查/修订 | 不推荐 |

### 6.7 Project Shared Memory 的检索引擎选型

| 方案 | 做法 | 优点 | 缺点 | 推荐度 |
|------|------|------|------|--------|
| **方案 A：SQLite FTS5 + 标签/实体匹配 + 可选 Embedding RRF 融合** | 默认零外部依赖（纯 DB 内 FTS5 + 写入时生成中英同义 tags）；配置 Embedding Provider 后自动启用向量余弦相似度做 RRF 融合 | 单二进制开箱即用；语义召回可平滑升级；无额外向量库运维负担 | 中文分词需配合 bigram/ngram 索引列或同义 tag 补齐 | **推荐** |
| **方案 B：引入独立向量库 / 图数据库（Qdrant / Neo4j）** | 全量依赖外部向量与图谱基础设施 | 极大规模语料（10 万+ 条目）下查询能力强 | 破坏 Matea 轻量部署优势，运维与同步复杂度过高 | 不推荐 |

---

## 7. 底层架构评估：替换为 Laravel Go（`https://laravel.com/go`）

> 事实核查基准（2026-12-10）：Laravel Go 由 Laravel 官方于 2026-12-02 发布首个 **0.x Beta**，采用 **MIT 协议**，直接构建在 Go 标准库 `net/http` 与 goroutine 之上，要求 **Go 1.27+**（当前 Matea `go.mod` 为 `go 1.26.3`）。

### 7.1 能力映射：为什么 Laravel Go 与 Matea 工作台高度契合

| Laravel Go 原生能力 | 对应 Matea 工作台痛点与可替代模块 | 工程收益评估 |
|---------------------|-----------------------------------|--------------|
| **Durable Workflows**（`workflows`，支持 `run.Do` 检查点与 `run.Sleep` 多日持久挂起，跨重启/部署恢复） | 替代手写多阶段 Mission 编排机与人工门禁（Human Gate）挂起恢复逻辑 | **极高**：多天等待 PM/架构师在 Dash 审批 PRD、节点失败定点重试、服务重启断点续跑几乎开箱即用 |
| **Queues**（DB / Redis / SQS 队列 + 重试、退避、超时、死信检查） | 替代手写 `internal/dispatcher/queue.go`，并天然承接异步 `MemoryConsolidator` 记忆整理与 `Staleness Lint` 定时任务 | **高**：减少自维护并发队列、孤儿任务扫描与重试逻辑 |
| **Typed Models + Compiled Migrations**（泛型强类型查询 + 编译进二进制的迁移，统一支持 SQLite / PostgreSQL / MySQL） | 替代 `internal/store/sqlite.go` 中数百行手写 SQL 与容错忽略错误的 `ALTER TABLE` 列表 | **高**：引入 Project / Team / WorkflowNode / Mission / Document / ProjectMemory 等 10+ 新表后，强类型关系查询（防 N+1 的 `With` 预加载）和规范迁移大幅降低维护成本，且未来可平滑切 Postgres |
| **File Storage**（Local Disk / S3 统一 API） | 承载 `MissionDocument` 的原型图、PDF、调研资料、生成的 PPTX 及 `artifacts` 构建产物附件 | **高**：单机落本地盘、团队部署切对象存储零业务改写 |
| **Broadcasting + Inertia Live Props**（支持 Vue 3，变更自动经 WebSocket 局部刷新前端 Props） | 升级 `web/src/views/Dashboard.vue` 为实时监测 Mission 卡片台 | **高**：不再手写大量 CRUD REST 样板与前端轮询/WebSocket 同步状态 |
| **Auth + Compile-time Policies + Notifications** | 替代手写 JWT / `internal/api/auth.go` 与部分 `internal/deliver` 通知管道 | **中**：开箱支持 OAuth 登录与细粒度 Project/Team 权限策略 |
| **Built on `net/http` + 随模块捆绑 Agent Docs/Skills** | 现有 Webhook Handler 与标准中间件可直接复用；且框架自带面向 AI 编码代理的规范文档与 Skills | **中**：符合 Matea 项目本身借助 AI 协作开发的模式 |

### 7.2 必须正视的风险与约束

1. **0.x Beta 稳定性风险**：Laravel Go 刚于 2026 年 12 月初进入首个 Beta，官方明确提示 **1.0 前可能包含 API 与配置的 Breaking Changes**。如果现在直接把已稳定运行至 Phase 2.6 的生产主干全量重写，会面临框架升级追赶成本。
2. **Go 工具链版本门槛**：Laravel Go 要求 **Go 1.27+**，而当前仓库 [go.mod](../../go.mod) 为 `go 1.26.3`，需同步升级本地开发、CI（`.github/workflows/ci.yml`）与发布流水线（`release.yml`）。
3. **部署形态权衡（单二进制 vs 多组件）**：
   - Matea 当前核心卖点之一是 `CGO_ENABLED=0` + `go:embed web/dist/*` 的**零外部依赖单二进制**。
   - Laravel Go 的 `Broadcasting` 默认依赖 Reverb（WebSocket 服务），Inertia 的 SSR 模式需要 Node 运行时。如果采用 Laravel Go，必须核实**「纯客户端渲染 Vue + 单进程内嵌/可选关闭 Broadcasting + SQLite」**的单二进制模式是否顺畅，避免把轻量工作台做重成必须配 Redis + Reverb + Node 的重型集群。
4. **API 形态取舍**：Inertia 极大减少 Web 工作台自身的前后端 API 样板，但 Matea 仍需保留标准 HTTP 接口供外部 Webhook（`/webhook/*`）、程序化集成与测试调用（Laravel Go 基于 `net/http`，两者可并存）。

### 7.3 核心资产保护边界（框架无关内核）

无论底座是否迁移到 Laravel Go，以下纯 Go 核心包必须保持**与 Web/ORM 框架零耦合**，只通过窄接口与外层交互：

```mermaid
flowchart TB
    subgraph Outer ["应用底座层（可替换：现有 net/http+SQLite 或 Laravel Go）"]
        WebUI["Web 工作台 / Dash（Vue 3 / Inertia）"]
        Orch["Mission 编排调度（Durable Workflow / Queue）"]
        RepoStore["持久化与附件（Models / Migrations / Storage）"]
        AuthPol["认证、权限策略与实时广播"]
    end

    subgraph Core ["框架无关核心领域包（100% 复用保留）"]
        AgentLoop["internal/agent（AgentLoop / ToolRegistry / MCP / Skills）"]
        Runners["internal/agents（builtin / hub-opencode / hub-hermes / git_sync）"]
        Sandbox["internal/sandbox（目录沙箱 / 命令白名单 / 审计）"]
        LLM["internal/llm（Provider Registry / OpenAI / Anthropic / 限流）"]
        VCSAdapter["internal/vcs（VCSProvider 接口 + Gitea/GitHub/Gitee 适配器）"]
    end

    Outer --> Core
```

### 7.4 底层迁移策略对比（待拍板）

| 方案 | 路径 | 优点 | 风险 / 成本 | 推荐度 |
|------|------|------|-------------|--------|
| **方案 1：Spike 先行 + v3 外壳切换（渐进双轨）** | 立即在独立 Spike 分支用 Go 1.27 + Laravel Go 验证 4 个关键点（SQLite 单二进制打包、Durable Workflow 人工审批挂起恢复、Vue 3 Live Props 卡片、挂载现有 `internal/agent` 内核）；验证通过后以 Laravel Go 构建 v3 工作台外壳并保留 v2 稳定维护 | 风险完全可控；用真实原型替代纸面猜测；一旦通过可直接享受 Durable Workflow 与强类型模型红利 | 需投入约 1 周做技术验证 Spike | **推荐** |
| **方案 2：先在现有标准库底座跑通 P0，待 Laravel Go 接近 1.0 再迁** | P0 先在现有 `net/http + SQLite + Vue SPA` 上落地 Project / Mission / 文档 / Dash 卡片，等 Laravel Go 稳定后再迁移 | 零框架踩坑风险，最快看到跨仓业务价值 | 在旧底座写的大量 CRUD、队列与状态机胶水代码后期需二次迁移 | 备选（若追求最快业务落地） |
| **方案 3：立即全量切 Laravel Go 重写主干** | 直接在主分支升级 Go 1.27 并替换所有路由、Store 与前端架构 | 一步到位无历史包袱 | 0.x Beta 踩坑会直接阻断现有功能与全部测试，风险最高 | 不推荐 |

---

## 8. 技术落地草案

### 8.1 数据表结构草案

以下表结构兼顾现有 SQLite（`internal/store/sqlite.go`）与未来迁移至 Laravel Go Migrations（SQLite / PostgreSQL）：

```sql
-- 1. 可插拔 VCS 提供方
CREATE TABLE vcs_providers (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL UNIQUE,
    driver          TEXT NOT NULL,          -- gitea | github | gitee | gitlab
    base_url        TEXT NOT NULL,
    auth_config     TEXT NOT NULL DEFAULT '{}', -- 加密/引用的凭据配置 JSON
    capabilities    TEXT NOT NULL DEFAULT '{}',
    status          TEXT NOT NULL DEFAULT 'active',
    created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 2. Project（业务边界；repos 可为空以支持非代码项目）
CREATE TABLE projects (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL,
    slug                TEXT NOT NULL UNIQUE,
    kind                TEXT NOT NULL DEFAULT 'software', -- software | general
    description         TEXT DEFAULT '',
    repo_links          TEXT NOT NULL DEFAULT '[]',       -- JSON: [{from, to, relation}]
    spec_archive_config TEXT NOT NULL DEFAULT '{}',       -- 可选 Git 归档配置
    default_policy      TEXT NOT NULL DEFAULT '{}',
    created_at          DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at          DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE project_repos (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id      INTEGER NOT NULL,
    vcs_provider_id INTEGER NOT NULL,
    repo_full_name  TEXT NOT NULL,          -- owner/repo
    role_tag        TEXT DEFAULT '',        -- frontend | backend | proto | docs
    default_branch  TEXT DEFAULT '',
    is_primary      INTEGER NOT NULL DEFAULT 0,
    UNIQUE(project_id, vcs_provider_id, repo_full_name),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (vcs_provider_id) REFERENCES vcs_providers(id) ON DELETE RESTRICT
);

-- 3. Agent 泛化扩展（在现有 agents 表上增量演进）
-- 新增列：
--   execution_mode TEXT NOT NULL DEFAULT 'code_analyze'
--     (code_analyze | code_write | code_review | doc_author | researcher | artifact_maker | coordinator)
--   persona        TEXT NOT NULL DEFAULT ''
--   output_schema  TEXT NOT NULL DEFAULT '{}'
--   skills         TEXT NOT NULL DEFAULT '[]'
--   vcs_provider_id INTEGER DEFAULT 0   (原 gitea_username / gitea_token 允许为空，仅代码写回型 Agent 必填)

-- 4. Team / Workflow 模板与节点定义
CREATE TABLE teams (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL UNIQUE,
    category        TEXT NOT NULL DEFAULT 'rd_pipeline', -- rd_pipeline | bugfix | research | content | custom
    mode            TEXT NOT NULL DEFAULT 'workflow',    -- workflow | pure_swarm
    description     TEXT DEFAULT '',
    workflow_spec   TEXT NOT NULL DEFAULT '{}',          -- JSON: nodes[]（含 single_agent / swarm_group / human_gate）
    created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 5. Project <-> Team 多对多提前绑定
CREATE TABLE project_teams (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id      INTEGER NOT NULL,
    team_id         INTEGER NOT NULL,
    is_default      INTEGER NOT NULL DEFAULT 0,
    repo_bindings   TEXT NOT NULL DEFAULT '{}',          -- JSON: { "fe-coder": "fe-app", "be-coder": "be-api" }
    policy_override TEXT NOT NULL DEFAULT '{}',
    created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(project_id, team_id),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE
);

-- 6. Mission（独立跨仓/通用任务真相）
CREATE TABLE missions (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    title            TEXT NOT NULL,
    project_id       INTEGER NOT NULL,
    team_id          INTEGER NOT NULL,
    team_snapshot    TEXT NOT NULL,                      -- 启动时固化 Team + 节点 + Agent 快照
    status           TEXT NOT NULL DEFAULT 'draft',      -- draft|running|waiting_approval|blocked|completed|failed|canceled
    current_node_key TEXT DEFAULT '',
    difficulty       TEXT DEFAULT '',                    -- S | M | L | XL
    external_anchor  TEXT DEFAULT '',                    -- 可选，如 gitea:1:owner/repo#42
    workflow_run_id  TEXT DEFAULT '',                    -- 预留：对接 Laravel Go Durable Workflow ID
    created_by       INTEGER DEFAULT 0,
    created_at       DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at       DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (project_id) REFERENCES projects(id),
    FOREIGN KEY (team_id) REFERENCES teams(id)
);

-- 7. Mission 文档与附件版本表（活文档总线）
CREATE TABLE mission_documents (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    mission_id    INTEGER NOT NULL,
    doc_key       TEXT NOT NULL,                         -- 如 prd / architecture / contract / research_report / deck
    doc_type      TEXT NOT NULL,                         -- prd | architecture | contract | report | outline | acceptance | artifact
    title         TEXT NOT NULL,
    content_md    TEXT DEFAULT '',
    artifact_path TEXT DEFAULT '',                       -- 本地或对象存储路径（图片/PDF/PPTX）
    artifact_mime TEXT DEFAULT '',
    version       INTEGER NOT NULL DEFAULT 1,
    is_active     INTEGER NOT NULL DEFAULT 1,
    author_type   TEXT NOT NULL DEFAULT 'human',         -- human | agent
    author_id     INTEGER DEFAULT 0,
    node_run_id   INTEGER DEFAULT 0,
    created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (mission_id) REFERENCES missions(id) ON DELETE CASCADE
);

-- 8. 流程节点执行记录（支撑 Dash 时间线与专家团并行追踪）
CREATE TABLE mission_node_runs (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    mission_id     INTEGER NOT NULL,
    node_key       TEXT NOT NULL,
    node_type      TEXT NOT NULL,                        -- single_agent | swarm_group | human_gate
    status         TEXT NOT NULL DEFAULT 'pending',      -- pending|running|waiting_approval|succeeded|failed|rejected
    staffing_plan  TEXT NOT NULL DEFAULT '{}',           -- 专家团节点本轮实际启用的成员快照
    summary        TEXT DEFAULT '',
    error          TEXT DEFAULT '',
    started_at     DATETIME,
    finished_at    DATETIME,
    FOREIGN KEY (mission_id) REFERENCES missions(id) ON DELETE CASCADE
);

-- 9. 分仓代码交付子任务（桥接现有 store.Task）
CREATE TABLE mission_work_items (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    mission_id      INTEGER NOT NULL,
    node_run_id     INTEGER NOT NULL,
    vcs_provider_id INTEGER NOT NULL,
    repo            TEXT NOT NULL,
    intent          TEXT NOT NULL,
    agent_id        INTEGER NOT NULL,
    task_id         INTEGER DEFAULT 0,                   -- 关联现有 tasks.id
    branch          TEXT DEFAULT '',
    pr_number       INTEGER DEFAULT 0,
    pr_url          TEXT DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'pending',     -- pending|running|pr_opened|merged|failed
    created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (mission_id) REFERENCES missions(id) ON DELETE CASCADE
);

-- 10. 现有 tasks 表增量字段（向后兼容单仓任务）
-- ALTER TABLE tasks ADD COLUMN mission_id INTEGER NOT NULL DEFAULT 0;
-- ALTER TABLE tasks ADD COLUMN node_run_id INTEGER NOT NULL DEFAULT 0;
-- ALTER TABLE tasks ADD COLUMN work_item_id INTEGER NOT NULL DEFAULT 0;
-- ALTER TABLE tasks ADD COLUMN output_sink TEXT NOT NULL DEFAULT 'vcs'; -- vcs | mission_doc

-- 11. Project 共享记忆活文档（L3 核心表：时态有效性 + 置信度 + 代码锚点）
CREATE TABLE project_memories (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id        INTEGER NOT NULL,
    page_key          TEXT NOT NULL,                       -- 主题句柄，如 arch/auth-jwt、proc/e2e-testing
    tier              TEXT NOT NULL,                       -- core | procedural | episodic | artifacts
    title             TEXT NOT NULL,
    summary           TEXT DEFAULT '',                     -- 供 L0 极简目录注入
    content_md        TEXT NOT NULL DEFAULT '',            -- Markdown 事实源正文
    tags              TEXT NOT NULL DEFAULT '[]',          -- JSON: 关键词/中英同义检索词
    source_refs       TEXT NOT NULL DEFAULT '[]',          -- JSON: 代码路径/PR/构建产物引用，供 Staleness Lint 校验
    source_mission_id INTEGER DEFAULT 0,                   -- 来源 Mission
    confidence        REAL NOT NULL DEFAULT 0.55,          -- 自动蒸馏 <= 0.80；人工审核确认 = 0.90
    status            TEXT NOT NULL DEFAULT 'active',      -- active | stale | archived
    pinned            INTEGER NOT NULL DEFAULT 0,          -- 人类置顶，禁止自动覆盖
    version           INTEGER NOT NULL DEFAULT 1,
    valid_from        DATETIME DEFAULT CURRENT_TIMESTAMP,
    valid_to          DATETIME,                            -- NULL 表示现行有效；被替代时写入失效时间
    superseded_by     INTEGER DEFAULT 0,                   -- 指向新版本 id（替代链）
    last_confirmed_at DATETIME,
    created_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
);
CREATE INDEX idx_project_memories_active ON project_memories(project_id, tier, status, valid_to);

-- 12. 零外部依赖检索索引（SQLite FTS5，同步触发器维护；后期可并列叠加 embedding 缓存表）
CREATE VIRTUAL TABLE project_memories_fts USING fts5(
    title, summary, content_md, tags,
    content='project_memories', content_rowid='id'
);

-- 13. 后台记忆整理员（MemoryConsolidator）提案与审核记录
CREATE TABLE memory_consolidation_runs (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id    INTEGER NOT NULL,
    mission_id    INTEGER NOT NULL,
    status        TEXT NOT NULL DEFAULT 'pending_review',  -- pending_review | applied | rejected | failed
    proposals     TEXT NOT NULL DEFAULT '[]',              -- JSON: [{op: ADD|SUPERSEDE|MERGE, page_key, diff, evidence}]
    reviewed_by   INTEGER DEFAULT 0,
    created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
    applied_at    DATETIME,
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
);
```

### 8.2 API / Handler 边界草案

无论采用现有 `internal/api/router.go` 的 REST 模式，还是迁移为 Laravel Go 的 Handler + Inertia 路由，领域操作边界保持一致：

| 域 | 端点 / Action | 用途 |
|----|---------------|------|
| **VCS 集成** | `GET/POST/PUT/DELETE /api/vcs-providers`、`POST /api/vcs-providers/{id}/test`、`GET /api/vcs-providers/{id}/repos` | 管理 Gitea/GitHub/Gitee 等可插拔托管方与仓库探测 |
| **Projects** | `GET/POST/PUT/DELETE /api/projects`、`PUT /api/projects/{id}/repos`、`PUT /api/projects/{id}/teams` | 管理多仓项目、仓间关系及与 Team 的提前绑定 |
| **Project 记忆** | `GET/POST/PUT /api/projects/{id}/memories`、`GET /api/projects/{id}/memories/search`、`GET /api/projects/{id}/memories/{pageKey}/history`、`POST /api/projects/{id}/memories/{memId}/confirm`、`GET/POST /api/projects/{id}/memory-consolidations/{runId}/approve` | 项目共享记忆 Wiki 浏览/编辑/置顶、混合检索、历史时点回溯、人工过目确认与整理提案审核 |
| **Teams** | `GET/POST/PUT/DELETE /api/teams` | 管理研发流 / 通用流 / 专家团模板与节点定义 |
| **Agents** | 复用 `/api/agents`，扩展 `execution_mode`、`persona`、`skills`、`output_schema` 与可选 `vcs_provider_id` | 创建与配置代码类或非代码类自定义 Agent |
| **Missions** | `GET /api/missions`（支持按 `project_id`/`status` 筛选，供 Dash 卡片消费）、`POST /api/missions`、`GET /api/missions/{id}`、`POST /api/missions/{id}/start`、`POST /api/missions/{id}/approve`、`POST /api/missions/{id}/reject`、`POST /api/missions/{id}/retry-node` | Mission 生命周期创建、启动、人工门禁放行/打回与排障重试 |
| **Documents** | `GET/POST /api/missions/{id}/documents`、`GET /api/missions/{id}/documents/{docKey}/versions`、`POST /api/missions/{id}/artifacts`、`GET /api/artifacts/{id}` | 在线编辑 PRD/架构/契约/报告、版本 Diff 与附件上传下载 |

### 8.3 跨仓执行与写回分流机制

1. **Read 阶段（跨仓只读判断）**：
   - 新增多仓只读上下文构建器：针对 `Project.repos[]` 按需浅 clone 或通过 `VCSProvider` API 读取目录树、契约文件（OpenAPI / Proto / Schema）与关键符号，在沙箱内以只读多子目录布局挂载（如 `workspace/mission_{id}/repos/fe-app`、`.../be-api`），同时按 L0 预算自动注入 `Project Shared Memory` 的核心地图与匹配角色的 `procedural` 规范，由架构师或分析师产出 `shared_brief` / `architecture` / `contract` 写回 `mission_documents`。
2. **Write 阶段（分仓落地，复用单仓内核）**：
   - 不在写阶段构造跨双仓合并大工作区；每个 `work_item` 映射为一条标准单仓 `store.Task`，直接复用现有 `internal/agents`（builtin 沙箱或 `hub-opencode` / `hub-hermes` + `git_sync`）完成 clone / 改代码 / 校验 / 建 PR，允许前后端并行执行。
3. **写回目标分流（解耦 `executor.writeBackToGitea`）**：
   - 当 `task.OutputSink == "mission_doc"` 时，Executor 不调用 Gitea 评论 API，而是将结构化结果写入 `mission_documents`、更新 `mission_node_runs` 状态、触发 Mission 推进下一个节点或进入 `waiting_approval`，并通过 Broadcasting / `deliver` 通知 Dash 与人类。
   - 当 `task.OutputSink == "vcs"` 时，走 `VCSProvider` 接口写回 PR 或评论，同时把 `pr_number` / `pr_url` 回填至 `mission_work_items`。
   - Mission 到达完成或关键里程碑时，入队触发后台 `MemoryConsolidator`，将本次需求变更、功能新增、测试流程更新与构建产物蒸馏为 L3 共享记忆提案。

### 8.4 前端工作台信息架构

- **Dash（`/`，重构 `web/src/views/Dashboard.vue`）**：
  - 顶部轻量栏：核心指标（进行中 Mission、待我审批、异常阻塞、系统健康状态灯）+ 主操作按钮「新建 Mission」。
  - 主体区：**Mission 监控卡片看板 / 卡片流**（支持按状态分栏或按 Project 筛选），每张卡片实时呈现当前节点、进度条、待审批徽章、分仓 PR / 产物列表；点击直接进入 Mission 详情。
- **Mission 详情（`/missions/:id`）**：
  - 左侧：流程节点与专家团执行时间线（高亮当前节点、可展开看单次 Agent 对话日志 `TaskConversation.vue`）。
  - 中央：活文档与产物工作区（PRD / 架构方案 / 接口契约 / 调研报告 / PPT 附件，支持在线编辑、版本对比、门禁放行/打回）。
  - 右侧：分仓 `WorkItems` 交付面板（各仓库分支、PR 状态、CI/审查结论）。
- **配置管理二级页**：
  - `/projects`：多仓项目配置、仓间关系与关联 Team 绑定（含席位→仓库映射），以及 **「共享记忆 Wiki」与「待审记忆变更」Tab**（按 `core / procedural / episodic / artifacts` 分类浏览、手动编辑置顶、审阅 Consolidator 变更 Diff 与过期告警）。
  - `/teams`：研发流 / 通用流 / 专家团模板编排（节点编排、单 Agent / 专家团切换、难度 staffing 规则）。
  - `/agents`：扩展自定义 Agent 创建（支持代码类与市场调研/PPT 等非代码类模板）。
  - `/integrations/vcs`：可插拔 Git 托管提供方配置（Gitea / GitHub / Gitee / GitLab）。
- **兼容保留**：原 `/tasks`、`/workflow`（单仓 Assign 排障）、`/config` 等运维页面收拢至「系统运维」分组继续保留。

---

## 9. 分阶段演进路线（P0–P3 + Laravel Go Spike）

演进原则：**先验证底座与打通「跨仓只读判断 + 独立 Mission」，再打通「多仓并行写 PR + 专家团嵌套 + 项目记忆自动沉淀」，始终保护存量 v2 可用性。**

| 阶段 | 核心交付 | 验收标准 / 业务价值 |
|------|----------|---------------------|
| **Spike（1 周，并行）** | **Laravel Go 可行性验证**：独立分支基于 Go 1.27 验证（1）Durable Workflow 挂起/重启恢复人工门禁；（2）SQLite + Vue 3 单二进制或精简部署可行性；（3）直接 import 现有 `internal/agent` / `internal/llm` 内核 | 输出 Spike 结论，正式拍板第 7.4 节底座迁移策略（方案 1 vs 方案 2） |
| **P0：独立工作台与跨仓只读** | `VCSProvider` 接口（Gitea 适配器）+ `Project`（支持 0..N 仓）+ `Mission` 独立创建 + `MissionDocument` 版本化存储 + `Project Shared Memory` 基础版（`project_memories` + FTS5 + L0/L1 只读检索）+ 写回目标分流 + 跨仓只读分析 + Dash Mission 监控卡片初版 | 人类可在 Dash 建跨仓或纯文档 Mission、上传 PRD 并手动维护项目核心记忆，让架构师/分析师跨前后端只读输出统一技术方案与影响面判断 |
| **P1：Team 绑定、研发流与记忆蒸馏** | `Team` 模板（`single_agent` + `human_gate` 节点）+ `project_teams` 多对多绑定与席位映射 + `team_snapshot` + 研发流 Pipeline 调度 + 分仓 `work_items` 并行写 PR（复用 `builtin/hub-*` + `git_sync`）+ Mission 完成后异步 `MemoryConsolidator`（含 Dash 变更审核） | 跑通「PRD → 架构师 → 人工确认 → 需求拆解 → 前后端并行提 PR → Review → 需求变更与测试流程自动沉淀进项目共享记忆」完整闭环 |
| **P2：专家团节点、通用 Agent 与记忆治理** | `swarm_group` 节点（难度评估 S/M/L/XL + 半自动/策略组队 + 汇总收敛）+ 非代码 Agent 泛化（市场调研员、PPT 撰写专家等）+ 附件存储（Local/S3）+ `Staleness Lint` 代码锚点过期校验与构建产物 `artifacts` 记忆索引 + Dash 实时推送 | 同一工作台既能跑软件专家团排障/研发，也能跑「市场调研专家团 → 人工审大纲 → PPT 专家生成附件」通用流程，且项目记忆具备防腐化治理 |
| **P3：多 VCS 生态与深度协同** | 接入 GitHub / Gitee / GitLab `VCSProvider` 适配器 + 可选里程碑 Git 文档仓冷归档 + 可选 Embedding RRF 语义融合检索 + 项目共享记忆只读 MCP 暴露（供本地 IDE/个人工具按需读取） | 真正完成从「Gitea 网关」到「多平台通用 AI 协同工作台」的完整转型 |

---

## 10. 阶段 0 已拍板决策与行动清单

### 10.1 已拍板的前置决策（2026-12-10 确认）

1. **底座演进路线（第 7.4 节 → 方案 1）**：先在现有代码库落地零返工前置解耦（`internal/vcs` 最小接口 + `Executor` `OutputSink` 写回分流 + SQLite FTS5 验证），同时独立开展 3–5 天 Laravel Go Spike（需升级/并装 Go 1.27+），根据 Spike 结论再拍板 P0/P1 主壳底座。
2. **需求文档与产物存储（第 6.1 节 → 方案 A 分阶段落地）**：P0 采用纯 Matea 内置存储（SQLite 版本化 `mission_documents` + 本地 `data/missions/{id}/artifacts/`），表结构预留 `spec_archive_config`，P3 再补可选里程碑 Git 文档仓冷归档。
3. **VCS 交付形态（第 6.2 节 → 方案 A）**：代码类 Mission 默认仅在有改动的子仓创建 PR（PR 正文回链 Matea Mission），主仓汇总 Issue 作为 Project 可选开关，不创建子仓镜像 Issue。
4. **P0 首期边界**：聚焦「独立 Mission + PRD/文档 + 跨仓只读判断 + 基础 Project Shared Memory + Dash 监控卡片」最小闭环；Team 模板、研发流 Pipeline 与多仓并行提 PR 归入 P1。

### 10.2 待推进事项

1. 完成阶段 0 零返工解耦（`T0.1` `internal/vcs`、`T0.2` `OutputSink` 写回分流、`T0.3` SQLite FTS5 与中文检索验证）。
2. 在独立目录执行 Laravel Go 4 项关键验证 Spike（Durable Workflow 挂起重启 / 单二进制 SQLite+Vue / 挂载纯 Go 内核 / Live Props 卡片）。
3. 准备一组真实前后端双仓样例项目与 PRD，作为 P0 端到端验收基准；其余未闭环细项（如第 6.5/6.7 节细粒度策略）随 P1/P2 启动前按需拍板。
