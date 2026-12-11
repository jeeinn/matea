# Matea 架构

本文给维护者审查，也给后来的开源贡献者和小型团队：看清 Matea **现在是什么**、**本分支已经写进代码但还没发布什么**、**已经拍板但还没做的是什么**。

设计讨论的长文在 [design-20261210-cross-repo-mission-and-agent-team.md](design-20261210-cross-repo-mission-and-agent-team.md)。那份文档里的开放对比和「先做 Laravel Go Spike」**不是**当前架构。与本文冲突时，以本文的「已拍板」为准。Hub 写任务的操作细节仍以 [HUB-BACKENDS.md](HUB-BACKENDS.md) 为准；部署步骤见 [DEPLOYMENT.md](DEPLOYMENT.md)。

## 0. 一句话定位与读者指南

**Matea 是面向小型团队与个人的 AI 协同工作台。** 人在工作台里组织项目、团队模板和任务；纯 Go 执行内核负责分析与改代码；结果由 Matea 自己写回可插拔的代码托管。当前唯一实现的托管驱动是 Gitea。单仓上的 Assign / @提及 / 斜杠命令继续可用，作为已经交付的执行内核，不要求老用户先迁到 Mission。

商业上同时准备两种形态，领域模型是同一套：

- **自部署（现在就能用的形态）**：一个静态二进制 + SQLite，不依赖 Redis、消息队列或独立 WebSocket 服务。
- **云端托管（后续产品形态）**：同一套 Project / Mission 模型，多租户和对象存储以后再加。仓库里没有云控制面。

读的时候先看标记，再看句子：

| 标记 | 含义 |
|---|---|
| **已在代码里** | 现行执行内核。单仓 Assign、builtin / Hub、沙箱、`git_sync` 都属于这一层，并且仍然有效。 |
| **本分支已落地但未发布** | 分支 `feat/mission-workbench` 里已经有类型、表和调用路径，尚未打进已发布版本。 |
| **已拍板尚未实现** | 架构决策已定，代码还没做到，或只留了常量 / 无条件更新，不能当成已上线。 |

当前 Vue 3 工作台是可用的管理面，随 `go:embed web/dist/*` 打进二进制。页面路由、卡片布局都不是架构契约。后期交互可以按 [Laravel Go](https://go.laravel.com) 官方推荐的 Inertia 一并重构。P1 不换这套 HTTP 底座（见第 7、8 节）。

## 1. 产品边界

### 做什么

- 用 **Project** 划业务边界（可以挂 0 个、1 个或多个仓库，也可以是纯文档 / 调研项目）。
- 用 **Team** 保存不常改的编排模板；用 **Mission** 保存一次任务的真相和状态。
- 用 **MissionDocument** 承载 PRD、架构说明、契约和报告；代码交付拆成多条 **WorkItem**，每条复用现有单仓 Task。
- 默认在进程内用 **builtin** Agent Loop 执行。需要时可选 `hub-opencode` 或 `hub-hermes`。
- **Matea 是写回代码托管的唯一权威方**：评论、开 PR、回收密钥都由 Matea 完成。

### 不做什么

- **不做 IM SDK。** 可选的 `deliver.webhook_url` 只是任务结束后的出站通知，不是聊天产品，也不把某个 Hub 的 IM 通道当成 Matea 的消息层。
- **不把写权限交给 Hub。** Hub 拿不到 admin token，也不能自己把「开 PR / 写评论」当成交付完成。`git_sync` 只允许 Hub 用**任务级** deploy key 推送唯一草稿分支 `matea/hub-{taskID}`；Matea fetch、做四要素校验、开 PR，并在终态回收密钥。静默退回 builtin 会把这套信任模型换成「Matea 用 Agent token 代 push」，属于权限放大，`git_sync` 路径不接受。
- **不做超级合并 git workspace。** 跨仓判断是只读的：多个仓浅克隆到同一沙箱下的 `repos/<owner>__<repo>`，只为阅读和影响面判断。写代码仍是「一个 WorkItem = 一条单仓 Task = 一个草稿分支 / 一个 PR」。不构造跨仓合并后一次 commit 的大工作区。
- **不假装已经有多租户、云控制面、GitHub / Gitee / GitLab 适配器、公开/私有智能体或内置经典智能体。** 这些见下文「已拍板尚未实现」。

## 2. 目标架构总图

工作台在上，领域模型在中，纯 Go 内核在下，代码托管在最外层。内核包（`internal/agent`、`internal/agents`、`internal/sandbox`、`internal/llm`、`internal/vcs`）不引用 Web 框架类型。它们位于 Go 的 `internal/` 树中，**外部 module 不能 import**。以后若换 HTTP 底座，外壳必须留在本 module 里调用这些包；若要拆成独立库，必须先把内核移出 `internal/`。这是换底座之前的约束，不是当前任务。

```mermaid
flowchart TB
    WB[MateaWorkbench]

    subgraph domain [Domain]
        Project
        Team
        Mission
        Doc[MissionDocument]
        WI[WorkItem]
    end

    subgraph kernel [GoKernel]
        Loop[AgentLoop]
        SB[Sandbox]
        LLMReg[LLMRegistry]
        Hub[HubBackend]
        GS[GitSync]
    end

    VCS[VCSProvider]

    WB --> Project
    WB --> Team
    Project --> Mission
    Team -->|"固化 team_snapshot"| Mission
    Mission --> Doc
    Mission --> WI
    WI --> Loop
    WI --> Hub
    Loop --> SB
    Loop --> LLMReg
    Hub --> GS
    GS -->|"Matea 校验后开 PR"| VCS
    Loop -->|"Matea 写回"| VCS
    Mission -->|"只读多仓"| VCS
```

图中的实线是目标分层。落地程度：

- **已在代码里**：`AgentLoop`、`Sandbox`、`LLMRegistry`、`HubBackend`、`GitSync`，以及单仓写回 Gitea。
- **本分支已落地但未发布**：`Project` / `Team` / `Mission` / `MissionDocument` / `WorkItem`，`VCSProvider` 接口和 Gitea 适配器，Mission 只读多仓浅克隆，写回分流（`vcs` 与 `mission_doc`）。
- **已拍板尚未实现**：GitHub / Gitee / GitLab 适配器（`internal/vcs` 里只有驱动名常量）、智能体公开/私有与内置经典智能体、用能力族替换 role 闭集。

单仓 Assign 不经过 Mission。它仍走第 4 节的现行流水线，直接进入同一个内核。

## 3. 领域模型

### 3.1 Project（业务边界）

**本分支已落地但未发布。** Project 是产品或知识库的边界，不是某一个 Git 仓库。

- `kind` 取 `software` 或 `general`。
- 经 `project_repos` 关联 **0..N** 个仓库。每条关联带 `vcs_provider_id`、`owner/repo`、可选 `role_tag`（如 frontend / backend）和 `is_primary`。
- 零仓库的 Project 可以只跑文档型 Mission；流水线遇到「分仓写 PR」节点且没有仓库时，会跳过该节点。
- `spec_archive_config` 预留给以后的 Git 文档仓冷归档，当前不执行归档。

### 3.2 Agent（智能体）

这里必须把目标和代码分开。

**已拍板尚未实现（目标模型）。** 用户只在「Agent 管理」里创建智能体。一个智能体就是执行身份，包含：

- 系统提示词
- **能力族**：有限的执行与权限边界（只读分析、写代码、审查、文档或调研等非写仓能力），用来保住沙箱和 `git_sync` 的分界。能力族不是岗位名称，Team 节点上也不再另选一套 role
- 模型与工具（含 MCP、Skills、ToolPack）
- **公开 / 私有**

系统内置一批可直接选用的经典智能体（尚未写入代码）：系统架构师、项目经理主理人、产品需求设计师、全栈研发工程师、QA 测试、市场品牌调研员。

Team 节点**只选择智能体**。节点 key 由系统生成，人不手写。业务分类不内置枚举：只有「默认」，其余由用户自定义，仅供统计。

Gitea 账号和仓库协作者是可选的**旧单仓直连能力**（让 Assign / @提及还能点到这个智能体）。它们不是智能体定义的一部分。非代码智能体不需要任何托管账号。

**已在代码里（现行模型，目标尚未替换）。** `store.Agent` 仍是：

- `role` 闭集：`analyze` | `coder` | `review`。创建和单仓触发都按这个闭集决定 Runner。
- `gitea_username` 可空。空用户名的工作台智能体不会被 Assign 匹配到（空用户名从不命中 `GetAgentByGiteaUsername`）。
- 没有公开/私有字段，没有内置经典智能体种子，没有 `execution_mode` 列。
- 同一 role 仍可建多个实例，用 `repos` 做仓库特化。

### 3.3 Team（低频编排模板）

**本分支已落地但未发布，节点形状仍是过渡实现。** Team 是可复用模板，不是某一次任务的运行态。Mission 启动时把节点、仓库绑定拍成不可变 `team_snapshot`，之后改模板不影响在途 Mission。

代码里的节点类型：

| `type` | 本分支行为 |
|---|---|
| `single_agent` | 派发一条任务，结果经 `mission_doc` 写回活文档。未填 `agent_id` 时按 `role_hint` 找智能体。 |
| `human_gate` | Mission 进入 `waiting_approval`，等人批准后再进下一节点。 |
| `parallel_work_items` | 为每个目标仓创建 WorkItem，各派发一条 `solve_issue`，`OutputSink=vcs`。 |
| `swarm_group` | 仅有常量。流水线的默认分支把它当成 `single_agent`，专家团组队没有执行路径。 |

内置预设 `DefaultStandardRDWorkflowSpec` 是三条手写节点：`architect_analyze` → `contract_approval` → `parallel_dev`。key 和 `role_hint` 都写在模板里。

**已拍板尚未实现：** 节点只保存选中的智能体；key 系统生成；人不再填 role。`teams.category` 今天仍是代码枚举（`rd_pipeline`、`bugfix`、`research`、`content`、`custom`）。目标是取消这套业务枚举，只保留「默认」，其它分类由用户自定义并只用于统计。`pure_swarm` 同样不是当前执行模型。

Project 与 Team 经 `project_teams` 多对多绑定，可标 `is_default`，并用 `repo_bindings` 把节点映射到具体仓库。这是本分支已有的表和读取路径。

### 3.4 Mission、MissionDocument、WorkItem

**本分支已落地但未发布。**

- **Mission** 是任务真相，键不再是 `(repo, issue_id)`。字段含 `project_id`、`team_id`、`team_snapshot`、`status`、`current_node_key`、可选 `external_anchor`（例如指向某个外部 Issue）、预留的 `workflow_run_id`（给以后的持久工作流，当前不接 Laravel Go）。
- **MissionDocument** 是活文档。同一 `doc_key` 写入新版本时递增 `version`，旧的活跃版本 `is_active=0`。正文在 SQLite；`artifact_path` 预留给附件。P0/P1 的产物以 Markdown 为主，存在 Matea 内，不强制 commit 到业务仓。
- **WorkItem** 是某个节点在某个仓库上的交付。它指向一条现有 `store.Task`（`mission_id` / `node_run_id` / `work_item_id`）。写代码的安全边界仍是这条单仓 Task。

`TeamID == 0` 的 Mission 仍可走本分支的自由模式：直接入队 `mission_analyze`，不固化流水线快照。这是兼容路径，不是目标上的第二种产品。

### 3.5 Mission 状态机

状态集合 **本分支已落地但未发布**：`draft`、`running`、`waiting_approval`、`blocked`、`completed`、`failed`、`canceled`。流水线会把分析节点写成 `running`，人工门禁写成 `waiting_approval`，分仓失败写成 `blocked`，走完写成 `completed`。

下面的迁移是 **已拍板尚未实现的目标不变量**。存储函数 `UpdateMissionStatus` 今天仍是无条件 `UPDATE`。`StartMission` 不拒绝已经处于 `running` 或 `waiting_approval` 的 Mission。自由模式的 `MissionDocSink.WriteResult`（`NodeRunID == 0`）会把状态写成 `waiting_approval`，不先看当前是不是 `completed`。因此迟到的任务结果仍可能把已完成任务刷回待审批。实现还在补齐，不能把不变量当成已经强制。

目标不变量：

1. `running` 与 `waiting_approval` 不允许再次启动。
2. `completed` 不允许被迟到的任务结果改回 `waiting_approval`。
3. 要重跑，必须显式重置（回到可启动状态并重新固化快照）。批准、失败重试都不是「再按一次启动」。

```mermaid
stateDiagram-v2
    [*] --> draft
    draft --> running: 启动并固化快照
    running --> waiting_approval: 到达人工门禁
    waiting_approval --> running: 批准后继续下一节点
    running --> blocked: 节点失败
    blocked --> running: 显式重试该节点
    running --> completed: 节点走完
    running --> failed: 不可恢复失败
    draft --> canceled: 废弃草稿
    waiting_approval --> canceled: 取消
    blocked --> canceled: 取消
    completed --> draft: 显式重置后才可再启动
```

图中没有 `completed --> waiting_approval`。那条边是目标上禁止的。

单仓 Issue 另有一套 **已在代码里** 的 `WorkflowContext` 阶段：`idle → analyzing → analyzed → developing → reviewing → done`。它只描述一个 `(repo, issue_id)`，不描述 Mission。两套状态机并存，直到单仓路径被明确弃用为止。当前没有这个弃用决定。

## 4. 请求流

### 4.1 现行单仓 Assign 流（已在代码里）

产品中心改成工作台之后，这条路径仍然是单仓直连的执行内核。v2 已去掉 Label 触发和 `routes` 表。触发源是 Assign、PR Request Reviewer、评论里的 @提及，以及 `/dev`、`/reply`、`/force`、`/matea reset`。

```mermaid
sequenceDiagram
    participant Gitea
    participant Ingress as ingress_gitea
    participant Disp as Dispatcher
    participant Resolver as EventResolver
    participant WF as WorkflowContext
    participant Queue as TaskQueue
    participant Exec as Executor
    participant Runner

    Gitea->>Ingress: POST /webhook/gitea
    Ingress->>Ingress: 验签、去重、解析为 Intent
    Ingress->>Disp: HandleEvent
    Disp->>Disp: 忽略 Agent 自己发出的事件
    Disp->>Resolver: Resolve
    Resolver-->>Disp: Agent、task_type、role
    Disp->>Disp: L1 结构门禁，L2 流程门禁
    Disp->>WF: Transition
    Disp->>Queue: 入队并绑定 Session
    Queue->>Exec: worker
    Exec->>Runner: 按 task_type 执行
    Runner-->>Gitea: Matea 写回评论或 PR
```

代码路径：`internal/ingress/gitea` → `internal/dispatcher`（`HandleEvent`、队列、Executor）→ `internal/workflow`（Resolver、L1/L2/L3、Session、生命周期）→ `internal/agents` Runner → 写回。

Resolver 与 task type（role 闭集仍是这里的真相）：

| 事件 | role | task_type |
|---|---|---|
| `issues.assigned` | analyze | `analyze_issue` |
| `issues.assigned`（无 bug 标签） | coder | `solve_issue` |
| `issues.assigned`（有 bug 标签） | coder | `fix_bug` |
| 评论 @提及 | analyze | `reply_comment` |
| 评论 @提及且已有 Session/PR | coder | `solve_comment` |
| `pull_request.review_requested` | review | `review_pr` |
| `issues.closed` / `pull_request.closed` | — | 不入队，走 Session 归档 |
| `issues.labeled`、`issues.unassigned` | — | 忽略 |

阶段机由 Gateway 自己维护，不从 Gitea 标签反推。L1 是结构性硬拒绝（例如没有 PR 不能 review），`/force` 绕不过。L2 是可配置的流程门禁（预设 `free` / `standard` / `strict`），soft 档可用 `/force` 继续。L3 只在评论里建议下一步。评论 `/matea reset` 或管理 API 将 context 置回 `idle` 并归档 Session。

coder 的 Session 工作区留在 `{workspace}/sessions/...`，下次 fetch + checkout，而不是每次全量克隆。

### 4.2 Mission 流（本分支已落地但未发布）

人在工作台创建 Mission（标题、Project、Team、初始文档），再启动。启动时固化 `team_snapshot`，然后按节点推进。

```mermaid
flowchart TD
    Create[CreateMission] --> Draft[status_draft]
    Draft --> Start[StartMission]
    Start --> Snap[FreezeSnapshot]
    Snap --> Node{node_type}
    Node -->|single_agent| Read[ReadOnlyAnalyze]
    Node -->|human_gate| Wait[waiting_approval]
    Node -->|parallel_work_items| Split[OneTaskPerRepo]
    Read --> Doc[MissionDocument]
    Doc --> Wait
    Wait -->|批准| Next[NextNode]
    Next --> Node
    Split --> Task[store_Task]
    Task --> Kernel[Builtin_or_Hub]
    Kernel --> PR[MateaOpensPR]
```

和目标模型的差距（**已拍板尚未实现**）：节点仍可能靠 `role_hint` 选人；key 仍是模板里的字符串；启动与写回尚未执行第 3.5 节的不变量。

跨仓只读发生在 `mission_analyze`（`MissionAnalyzeRunner`）：按 Project 的仓库列表浅克隆到 `repos/<owner>__<repo>`，挂上只读工具包，并注入项目记忆的只读检索。零仓库则只根据 Mission 文档和项目记忆写方案。分析结果进 `mission_documents`，不推分支。

分仓开发发生在 WorkItem：每条是独立的 `solve_issue`，上下文里带上 PRD 和 `shared_brief` 的摘录，`OutputSink` 为 `vcs`，走第 5 节的写任务内核。PR 描述应回链 Mission。默认不为每个子仓再镜像一张 Issue。

写回分流 **本分支已落地但未发布**：`OutputSink` 为 `vcs`（或空）时走原来的 Gitea 评论/PR；为 `mission_doc` 时写入活文档并推进 Mission，不调用 Gitea 评论 API。

## 5. 执行内核

本节描述 **已在代码里** 的内核。Mission 只是新的调用方。内核保持纯 Go，不依赖 Web 框架。默认后端是 **builtin**。`hub-*` 是可选路径：下载二进制、配好 LLM、建好智能体就可以用；Hub 要额外进程，并遵守下面的信任模型。

### 5.1 Runner 与 Agent Loop

`RunnerFactory` 按 **task type** 选择 Runner（task type 由单仓 Resolver 或 Mission 节点决定）：

| task type | Runner | 行为摘要 |
|---|---|---|
| `analyze_issue` | AnalyzeRunner | 优先浅克隆 + 短只读 Loop；克隆失败则降级为单次 LLM，结果是评论 |
| `review_pr` | ReviewRunner | 取 PR diff，LLM 审查，结果是评论 |
| `reply_comment` | InteractionRunner | 带最近评论历史，结果是评论 |
| `solve_issue` / `fix_bug` | 写任务 | 沙箱或 Hub + git，有变更则 commit / push / 开 PR |
| `mission_analyze` | MissionAnalyzeRunner | **本分支**：只读多仓 + 活文档写回 |

builtin 的多轮循环在 `internal/agent`：把消息和工具定义交给 LLM；有 tool call 就在沙箱里执行并追加结果；没有 tool call 就结束。迭代有上限（量级约 20 轮，具体以 Loop 配置为准）。

默认工具都限制在工作区路径内：`read_file`、`write_file`、`list_files`、`search_code`、`rg`、`run_command`、`apply_diff`、`tree`、`git_log`、`git_blame`，另加 MCP 与 Skills。分析任务使用更窄的只读 ToolPack。项目记忆工具只有检索和阅读，没有写入（见第 6 节）。

工具调用走 OpenAI 兼容的 function calling（DeepSeek、Qwen、Ollama 等经 `OpenAICompatibleProvider`）。Anthropic 适配器做对话补全，请求体没有工具字段，不走这套工具循环。

Prompt 优先级仍是：DB 中激活的 `prompt_history` → Agent 自己的 `system_prompt` → 配置模板 → 内置模板。

### 5.2 沙箱

沙箱不是 Docker。它是目录隔离加命令白名单（git、go、python、node，以及 cat、ls、grep、rg 等），加路径检查、单命令超时（默认 5 分钟）、任务超时、输出上限（默认 1MB）和 SQLite 审计（`operation_logs`）。

- 单仓 coder：Session 级持久工作区，任务结束不删目录，由 Session 生命周期按 TTL 和磁盘上限回收。
- 无 Session 时退回 `baseDir/task_{id}`。
- Mission 只读分析：独立工作区里的多仓浅克隆，用于阅读；不在这里做跨仓合并提交。
- 分支名强制 `matea/` 前缀。Hub 草稿分支是 `matea/hub-{taskID}`。

这个边界够用的前提是命令来自白名单、路径出不了工作区。它没有内核级隔离，不适合运行不可信的任意代码。

### 5.3 HubBackend：builtin 与可选 Hub

`HubBackend`（`internal/agents`）把执行收成同一异步契约：`Submit` 尽快返回可持久化的 `Handle`，调用方 `Poll` 直到终态，`Cancel` 尽力停止。builtin 也实现该接口；同步实现可以在 `Submit` 里跑完，但调用方不能假设一定同步。

`Handle` 落在 `hub_handles`。进程重启后重接仍存活的远程 run。已有非终态 Handle 时，写任务只 `Poll` 原 session，不再建第二个。没有 Handle 的孤儿 running 任务会被标失败，避免空 PR。

| 后端 | 位置 | 说明 |
|---|---|---|
| `builtin` | 默认，已在代码里 | Matea 进程内 Loop + 沙箱。LLM 读 `llm.providers`。 |
| `hub-opencode` | 可选，已在代码里 | 分析 / 审查 / 回复 / 写任务。Hub 自管模型；写任务走 `git_sync`。 |
| `hub-hermes` | 可选，已在代码里 | Hermes Runs API，与 OpenCode 同一套 `git_sync` 契约。 |
| 其它 `hub-*` 名字 | 未实现 | 未知名字必须报错，禁止静默落到 builtin。 |

非写任务两条轨互斥：解析到已配置的 Hub 就 `Submit`/`Poll`，否则走内置 Runner。写任务同样二选一，见下节。

### 5.4 git_sync 信任模型（写任务）

Hub 写任务的工作区传输只有 `git_sync`。契约是 Prepare → Approve → Cleanup（`WorkspaceTransport`）。

**谁握有密钥：** Prepare 时 Matea 经 Gitea keys API 签发**任务级**读写 deploy key，放进 `GitSyncInfo` 交给 Hub。Hub 自己 clone、commit、push。Matea 不替 Hub push。admin token 不进 Hub。

`GitSyncInfo` 的约束包括：`CloneURL`、`PrivateKey`、唯一可推的 `DraftBranch`（`matea/hub-{taskID}`）、`BaseBranch`、`BaseHEAD`、续作锚点 `AnchorHEAD`（空则用 `BaseHEAD`）、`RequiredFooter`（`matea-task-id: {taskID}`）、`HubPush: true`。

**Approve 时的四要素**（对 fetch 回来的证据，不信任 Hub 的自述）：

1. **分支独占。** Hub 推送的必须是 `matea/hub-{taskID}`。Gitea deploy key 没有分支粒度，所有权靠应用层校验，并与 `hub_handles` 的 task id 对齐。
2. **起点锚定。** 锚点（续作用 Session 的 `LastHead`，否则用 Prepare 时的 `BaseHEAD`）必须是 draft head 的祖先。base 分支自 Prepare 以来若漂移，任务失败并告警，**不自动 rebase**。
3. **footer。** 锚点到 DraftHEAD 之间每个新 commit 都带 `matea-task-id: {taskID}`。续作只签署自己的 commit。
4. **diff 白名单。** 变更路径对照内置拒绝规则和该后端的 `allowed/denied_paths`。违规是 `DiffPolicyViolationError`。

通过之后 Matea 开 PR，并把权威 head 写回 Session 的 `LastHead`，供下一次续作。任务到达终态就删 deploy key（删除可重试）。Executor 约每 10 分钟扫一次孤儿 key，带约 30 分钟宽限，避免误删在途任务。

健康检查失败在 Prepare 之前就让任务失败。配置里过时的 `allow_fallback_builtin` **不被 git_sync 接受**：静默改走 builtin，会从「Hub 用任务密钥推草稿」变成「Matea 用 Agent token 代 push」。

builtin 写任务仍由 Matea 在沙箱里 clone / commit / push / 开 PR，使用 Agent 自己的托管凭据。这是默认路径。选了 Hub 就不能在失败时悄悄换成这条路径。

### 5.5 出站通知

`deliver` 是可选 HTTP 回调，不是 IM。Hub 若在结果里要求投递而没有配置 `deliverClient`，记为配置错误。builtin 未配置 `webhook_url` 时直接跳过。单次任务至多投递一次。

## 6. 记忆与文档真相

记忆分四层。共享事实放在 Matea 里，人能读、能改。个人跨端记忆留在进程外。业务智能体不并发改写项目记忆。

```mermaid
flowchart TB
    L1[L1_Working]
    L2[L2_MissionDocument]
    L3[L3_ProjectMemory]
    L4[L4_Personal]

    L1 -->|"节点产出写入活文档"| L2
    L2 -->|"后台整理员蒸馏"| L3
    L3 -->|"只读检索注入"| L1
    L4 -.->|"进程外，按需只读"| L1
```

| 层 | 是什么 | 标记 |
|---|---|---|
| L1 工作记忆 | 一次节点或 Session 里的对话、工具输出、草稿工作区。节点或会话结束后归档，不直接晋升为项目事实。 | 载体 **已在代码里**（Session、任务对话、沙箱）。「L1」这个名字是目标分层。 |
| L2 Mission 文档 | 同一次 Mission 内跨节点共享的 PRD、架构、契约、报告。版本化，人可改。 | **本分支已落地但未发布**（`mission_documents`）。 |
| L3 Project 共享记忆 | 跨 Mission 的项目 Wiki。分区 `core` / `procedural` / `episodic` / `artifacts`。正文是 Markdown。 | 表、FTS5、替代链、整理员 **本分支已落地但未发布**。按代码锚点做周期 lint **已拍板尚未实现**。 |
| L4 个人跨端记忆 | 例如 omem：个人在 Cursor / Claude Code 等客户端之间的私有记忆。 | **边界，不在 Matea 进程内。** 不做成 Matea 的表。以后可以只读引用，不把项目机密写进个人库。 |

L3 的四块分区：

| 分区 | 内容 | 演化 |
|---|---|---|
| `core` | 架构事实、多仓契约、术语、决策 | 不靠时间衰减。变更用替代链，不物理删除。 |
| `procedural` | 构建、测试、环境、审查红线 | 长期有效，按角色注入摘要。 |
| `episodic` | 需求变更、功能摘要、历史 Mission 结论 | 带时间线，检索看现行版本。 |
| `artifacts` | 产物的元数据：版本、路径、验收状态 | 大文件本体在文件存储；这一层只存索引。对象存储是云托管以后的事，自部署用本地路径。 |

检索 **本分支** 使用 SQLite FTS5。中文用二元组 token 补 `unicode61`，不引入独立向量库。`stale` 默认不进结果；显式包含时降权。字段上已有 `valid_from` / `valid_to` / `superseded_by`、`confidence`、`pinned`、`source_refs`。

写入规则：

- 业务 Agent 只有 `project_memory_search`、`project_memory_read`、`project_memory_history`。
- Mission 里程碑由后台整理员（`MemoryConsolidator`）产出 ADD / SUPERSEDE / MERGE 提案。自动入库置信度封顶 0.80；人确认后到 0.90。`pinned` 条目拒绝自动覆盖。
- 专家团并行期间即使将来存在，也只写 L2，不直接改 L3。

长文档不整篇塞进每一次 LLM 调用：注入摘要，正文由只读工具按需取。这是本分支分析 Runner 的方向；摘录仍有长度上限，完整的预算器还不是独立子系统。

单仓时代的 `memories` 表（按 repo + issue 的扁平 KV，如 `analysis_summary`）**已在代码里**，继续服务旧的单 Issue 记忆。它不是 L3。

## 7. 部署与开源 / 托管边界

### 7.1 自部署（已在代码里）

面向愿意自己跑进程的个人和小团队：

- Go 静态二进制（`CGO_ENABLED=0`；SQLite 用纯 Go 的 `modernc.org/sqlite`）。
- 数据库 SQLite WAL，单写者。
- 管理面静态资源嵌进二进制。不配 Redis、不配 Reverb、不配独立向量库就能跑 builtin。
- 配置：`config.yaml`（支持 `${VAR}`）＜ 数据库 `system_config` 覆盖 ＜ 代码默认值。无配置文件时首次启动写最小 bootstrap。
- 密钥不进仓库。Webhook 必须验签。生产必须改默认管理员密码和 `auth.jwt_secret`。

Hub 是可选的额外进程，不是自部署的必选项。

### 7.2 云端托管（已拍板尚未实现）

云托管是以后的产品形态，不是另一套领域模型。租户、配额、对象存储上的附件、控制面都还没有。文档和代码里出现的 `artifact_path`、本地 `data/` 目录，都是单机存储，不是多租户对象存储。

开源定位不变：小团队和个人可以完整自部署。托管只是同一套 Project / Team / Mission 的运营方式，不把单二进制路径拆掉。

### 7.3 Laravel Go 与前端底座

**已拍板：P1 不换底座。** P1 在现有标准库 `net/http` + SQLite 上把研发流跑稳。换底座是 P1 稳定之后的独立决策，不是本分支的任务。

[Laravel Go](https://go.laravel.com) 当前是 0.x，要求 **Go 1.27+**。本仓库 `go.mod` 为 **Go 1.26.3**，依赖里没有 Laravel Go。它的 Durable Workflow 适合「人几天后才来审批」这种挂起，和 Mission 的 `waiting_approval` 同形。Broadcasting 依赖外部 Reverb；若把它变成必选，就破坏第 7.1 节的零外部依赖。所以即使将来采用，自部署也必须能关掉 Broadcasting，继续单进程 + SQLite。

前端：现有 Vue 3 + Element Plus 只是管理面。后期交互用 Laravel Go 推荐的 Inertia 重构即可，不必把今天的路由表写成领域 API 的形状。Webhook、程序化调用仍保留普通 HTTP。

内核约束（现在就要遵守，换底座时也不放宽）：

- `internal/agent`、`internal/agents`、`internal/sandbox`、`internal/llm`、`internal/vcs` 不 import 任何 Web 框架。
- 上述包在 `internal/` 中，外部 module 无法引用。Laravel 外壳若出现，应作为本 module 的适配层调用它们，而不是把内核耦进框架类型。

## 8. 进化顺序

按「先让研发流在现有底座上跑稳」排序。

**已在代码里（已交付的执行内核）**

- 单仓 Assign 三件套：Resolver、WorkflowContext、Session、L1/L2/L3。
- builtin Agent Loop、沙箱、OpenAI 兼容 LLM。
- 可选 `hub-opencode` / `hub-hermes`，以及 `git_sync` 四要素；Matea 开 PR。
- 单二进制 + SQLite 自部署。

**本分支已落地但未发布（P0/P1 的代码切片，尚未发布）**

- `VCSProvider` 接口与 Gitea 适配器；Project（0..N 仓）。
- Mission、版本化文档、WorkItem、`team_snapshot`。
- 三段式研发流预设：只读分析 → 人工门禁 → 分仓各开一条写任务。
- `OutputSink`：`mission_doc` 与 `vcs`。
- 项目记忆表、FTS5、置信度与置顶保护、后台整理提案；分析任务上的只读记忆工具。

**已拍板尚未实现**

- 智能体公开/私有，以及六类内置经典智能体。
- 用能力族替换 `analyze|coder|review`；Team 节点只选智能体；节点 key 自动生成；业务分类只留「默认」加用户自定义统计项。
- Gitea 账号从智能体定义中移出，只保留为单仓直连的可选绑定。
- Mission 状态不变量的强制（拒绝重复启动、拒绝迟到结果回写 `completed`、显式重置）。
- GitHub / Gitee / GitLab 适配器。
- 按 `source_refs` 周期把过期记忆标 `stale` 的 lint。
- 专家团节点的真正执行（今天只有 `swarm_group` 常量）。
- Laravel Go 换底座，以及用 Inertia 重构管理面。排在 P1 研发流稳定之后，单独决策。
- 云托管的多租户和对象存储。

P1 的完成标准是：在现有标准库上，一条跨仓 Mission 能从文档走到分仓 PR，并且写任务仍遵守第 5.4 节。达到这个标准之前不启动换底座。

## 9. 与代码包的对照

`github.com/jeeinn/matea` 是单一 module。下表的「新增」都还在 `feat/mission-workbench` 上演进，没有单独发布。

| 包 | 标记 | 职责 |
|---|---|---|
| `internal/ingress/gitea` | 已在代码里 | Gitea Webhook：验签、去重、解析、`Intent`。立刻返回 200，异步交给 Dispatcher。 |
| `internal/workflow` | 已在代码里 | 单仓 EventResolver、阶段机、L1/L2/L3、Session、TTL 与磁盘回收。 |
| `internal/dispatcher` | 已在代码里，Mission 部分为本分支 | 队列、Executor、写回。本分支增加 Mission 流水线、`OutputSink`、`MissionDocSink`、记忆整理入口。 |
| `internal/agents` | 已在代码里，分析 Runner 为本分支 | Runner、Agent 注册表、Hub、`git_sync`。本分支增加 `MissionAnalyzeRunner`。 |
| `internal/agent` | 已在代码里 | Tool-Use 循环与工具注册。项目记忆三个只读工具是本分支加上的，接口不依赖 Web 框架。 |
| `internal/sandbox` | 已在代码里 | 目录沙箱、Git 封装、审计。 |
| `internal/llm` | 已在代码里 | Provider 注册表、OpenAI 兼容客户端、Anthropic 对话客户端、限流。 |
| `internal/gitea` | 已在代码里 | Gitea HTTP API（Issue、PR、仓库、管理员、deploy key）。内核和 VCS 适配器都还调用它。 |
| `internal/vcs` | 本分支新增，仍在演进 | `Provider` 最小契约（仓库只读、PR、评论、deploy key）。已实现 Gitea。`github` / `gitee` / `gitlab` 只是常量。 |
| `internal/store` | 已在代码里，工作台表为本分支 | SQLite 迁移与 CRUD。本分支增加 projects、teams、missions、documents、work items、project_memories、整理提案。 |
| `internal/mcp` | 已在代码里 | MCP 客户端与注册。 |
| `internal/api`、`internal/auth`、`internal/config` | 已在代码里，工作台 handler 为本分支 | 管理 HTTP、JWT、YAML 与热更新。这里是管理面，不是领域真相。 |
| `web/` | 当前管理面 | Vue 3 工作台。可以整体换成 Inertia，而不改内核包。 |

测试仍按这个边界拆：需要内存 SQLite、HTTP 和 Mock 的放 `tests/integration/`；其余放对应包的 `*_test.go`。Mission 流水线的包内测试在 `internal/dispatcher` 与 `internal/store`，它们覆盖的是本分支行为，不是已发布契约。
