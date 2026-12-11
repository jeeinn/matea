# Matea 架构

本文给维护者审查，也给后来的开源贡献者和小型团队：看清 **目标架构是什么**、**本分支已经写进代码但还没发布什么**、**执行内核留下什么**、**代码里仍在但必须删掉的旧路径是什么**。

设计讨论的长文已归档，见 [archived/design-20261210-cross-repo-mission-and-agent-team.md](archived/design-20261210-cross-repo-mission-and-agent-team.md)。现行架构以本文为准。那份文档里的开放对比和「先做 Laravel Go Spike」不是当前架构。与本文冲突时，以本文的「已拍板」为准。Hub 写任务的操作细节仍以 [HUB-BACKENDS.md](HUB-BACKENDS.md) 为准；部署步骤见 [DEPLOYMENT.md](DEPLOYMENT.md)。仓库里若仍有页面把 Gitea Issue 上的 Assign、@提及或斜杠命令写成产品入口，那些句子描述的是下面标成待删除的旧路径。

## 0. 一句话定位与读者指南

**Matea 是面向小型团队与个人的 AI 协同工作台。** 人在某个 Project 里创建 Mission，并选好 Team 或智能体。纯 Go 执行内核负责分析与改代码。结果由 Matea 自己写回可插拔的代码托管。当前唯一实现的托管驱动是 Gitea。

产品入口只在 Matea 工作台。Gitea Issue 上的 Assign、@提及、斜杠命令不是入口。每个 Project 用一个 Git 成员访问它的仓库；项目里的智能体共用这一个身份，再用 commit trailer 区分是谁做的。

商业上同时准备两种形态，领域模型是同一套：

- **自部署（现在就能用的形态）**：一个静态二进制 + SQLite，不依赖 Redis、消息队列或独立 WebSocket 服务。开源面向小团队和个人。
- **云端托管（后续产品形态，尚未实现）**：同一套 Project / Team / Mission 模型，多租户和对象存储以后再加。仓库里没有云控制面。

读的时候先看标记，再看句子：

| 标记 | 含义 |
|---|---|
| **目标架构** | 已经拍板的产品形状。其中还没写进代码的部分，不能当成已经上线。 |
| **本分支已落地但未发布** | 分支 `feat/mission-workbench` 里已经有类型、表和调用路径，尚未打进已发布版本。 |
| **执行内核，保留并收紧** | 沙箱、AgentLoop、工具、HubBackend、草稿分支校验。Mission 的 WorkItem 继续调用它们。Hub 不得持有管理员凭据。Matea 仍是开 PR 和写评论的唯一写方。 |
| **代码里仍在，待删除** | 旧路径今天还能跑通。它不是兼容层，也不是要长期保留的产品路径。新功能不得再依赖它。 |

当前 Vue 3 工作台是可用的管理面，随 `go:embed web/dist/*` 打进二进制。页面路由、卡片布局都不是架构契约。Laravel Go 是 P1 研发流稳定之后的底座和 UI 选项，不是现在要做的事（见第 8 节）。

## 1. 产品边界

### 做什么

- 用 **Project** 划业务边界（可以挂 0 个、1 个或多个仓库，也可以是纯文档 / 调研项目）。
- 每个有仓库的 Project 配置 **一个 Git 成员**。用公钥 / deploy key 把这个身份加到该 Project 的各个仓库上，权限按仓授予。
- 用 **Team** 保存不常改的编排模板；用 **Mission** 保存一次任务的真相和状态。人在工作台里建 Mission，并选择 Team 或智能体。
- 用 **MissionDocument** 承载 PRD、架构说明、契约和报告。代码交付拆成多条 **WorkItem**。每条 WorkItem 是一次单仓执行，不是另一套产品。
- 默认在进程内用 **builtin** Agent Loop 执行。需要时可选 `hub-opencode` 或 `hub-hermes`。
- **Matea 是写回代码托管的唯一权威方**：开 PR、写审查评论、回收任务期间多发的钥匙，都由 Matea 完成。

### 不做什么

- **不以 Gitea Issue 上的 Assign、@提及、斜杠命令作为产品入口。** 这些触发今天还在代码里，属于待删除的旧路径（第 4.2 节）。
- **不为每个智能体建一个 Gitea 机器人账号，也不使用站点管理员 Token。** 不自动建用户、不加协作者、不安装系统 Webhook。
- **不把 deploy key 说成可以开 PR。** Gitea 的 deploy key 不能调用 PR API。推分支靠公钥；开 PR 和写评论靠项目成员自己的、范围限于相关仓库的用户 Token。
- **不做 IM SDK。** 可选的 `deliver.webhook_url` 只是任务结束后的出站通知，不是聊天产品，也不把某个 Hub 的 IM 通道当成 Matea 的消息层。
- **不把写权限交给 Hub。** Hub 拿不到管理员凭据，也不能自己把「开 PR / 写评论」当成交付完成。草稿分支仍由 Matea 校验。静默退回 builtin 会把信任模型换成另一套代 push，`git_sync` 路径不接受。
- **不做超级合并 git workspace。** 跨仓判断是只读的：多个仓浅克隆到同一沙箱下的 `repos/<owner>__<repo>`，只为阅读和影响面判断。写代码仍是「一个 WorkItem = 一条单仓 Task = 一个草稿分支 / 一个 PR」。
- **不假装已经有多租户、云控制面、GitHub / Gitee / GitLab 适配器、公开/私有智能体、内置经典智能体，或项目级 Git 身份。** 这些见下文「目标架构」和「已拍板尚未实现」。

## 2. 目标架构总图

工作台在上，领域模型在中，纯 Go 内核在下，代码托管在最外层。内核包（`internal/agent`、`internal/agents`、`internal/sandbox`、`internal/llm`、`internal/vcs`）不引用 Web 框架类型。它们位于 Go 的 `internal/` 树中，外部 module 不能 import。以后若换 HTTP 底座，外壳必须留在本 module 里调用这些包；若要拆成独立库，必须先把内核移出 `internal/`。这是换底座之前的约束，不是当前任务。

```mermaid
flowchart TB
    WB[MateaWorkbench]

    subgraph domain [Domain]
        Project
        GitMember[ProjectGitMember]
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
    Project --> GitMember
    Project --> Mission
    Team -->|"固化 team_snapshot"| Mission
    Mission --> Doc
    Mission --> WI
    WI --> Loop
    WI --> Hub
    Loop --> SB
    Loop --> LLMReg
    Hub --> GS
    GitMember -->|"deploy key 按仓授权"| VCS
    GS -->|"校验草稿分支后，Matea 用项目 Token 开 PR"| VCS
    Loop -->|"Matea 写回"| VCS
    Mission -->|"只读钥匙浅克隆"| VCS
```

图中的实线是目标分层。落地程度：

- **执行内核，保留并收紧**：`AgentLoop`、`Sandbox`、`LLMRegistry`、`HubBackend`、`GitSync` 的草稿分支校验，以及「Matea 开 PR / 写评论」。
- **本分支已落地但未发布**：`Project` / `Team` / `Mission` / `MissionDocument` / `WorkItem`，`VCSProvider` 接口和 Gitea 适配器，Mission 只读多仓浅克隆，写回分流（`vcs` 与 `mission_doc`）。
- **目标架构，尚未实现**：`ProjectGitMember`（每 Project 一个 Git 身份、按仓 deploy key、仓库范围的用户 Token、`Co-authored-by` trailer）。GitHub / Gitee / GitLab 适配器同样未实现。
- **代码里仍在，待删除**：入站 Webhook、Assign / @提及 / 斜杠命令、每 Agent 一个 Gitea 用户、`gitea.admin_token` 自动供给、以 `(repo, issue)` 为产品真相的 `WorkflowContext`。它们不出现在上图里。

单仓执行留下，但是 Mission 的 WorkItem，不是与 Mission 并列的产品。

## 3. 领域模型

### 3.1 Project 与项目 Git 成员

**Project 本身：本分支已落地但未发布。** Project 是产品或知识库的边界，不是某一个 Git 仓库。

- `kind` 取 `software` 或 `general`。
- 经 `project_repos` 关联 **0..N** 个仓库。每条关联带 `vcs_provider_id`、`owner/repo`、可选 `role_tag`（如 frontend / backend）和 `is_primary`。
- 零仓库的 Project 可以只跑文档型 Mission；流水线遇到「分仓写 PR」节点且没有仓库时，会跳过该节点。
- `spec_archive_config` 预留给以后的 Git 文档仓冷归档，当前不执行归档。

**项目 Git 成员：目标架构，尚未实现。** 每个 Project 配置一个 Git 成员，作为该项目的 Git 身份。项目内所有 Agent / Team 成员 clone、commit、push 都共用这一个身份。Committer 是这个项目 Git 成员。

- 用 **公钥 / deploy key** 把该身份加到这个 Project 的各个仓库。权限按仓授予：只读仓只给读，要提 PR 的仓给写。
- 只读分析用只读钥匙浅克隆。写 WorkItem 用写钥匙推草稿分支。
- 智能体之间不靠「每人一个 Gitea 账号」区分。区分作者靠 commit trailer：`Co-authored-by: 智能体名称 <稳定邮箱>`。邮箱跟这个智能体绑定，不要求它在 Gitea 上对应一个可登录用户。
- 代码里还没有项目级 Git 成员、按仓钥匙或 `Co-authored-by` 写入。今天的 push 仍走第 4.2 节那种按 Agent 发放的托管凭据。

### 3.2 Agent（智能体）

**目标架构，尚未完全实现。** 智能体与角色二合一：人只在「Agent 管理」里创建或选用智能体，不再另维护一套 role 闭集，也不在 Team 节点上再选角色。一个智能体包含：

- 系统提示词
- 执行边界（只读分析、写代码、审查，或文档 / 调研这类非写仓工作），用来保住沙箱和写任务的分界
- 模型与工具（含 MCP、Skills、ToolPack）
- **公开 / 私有**
- 用于 `Co-authored-by` 的显示名和稳定邮箱

系统内置一批可直接选用的经典智能体（尚未写入代码）：系统架构师、项目经理主理人、产品需求设计师、全栈研发工程师、QA 测试、市场品牌调研员。

Team 节点**只选择智能体**。节点 key 由系统生成，人不手写。业务分类不内置枚举：只有「默认」，其余由用户自定义，仅供统计。

**代码里仍在，待替换。** `store.Agent` 今天仍是：

- `role` 闭集：`analyze` | `coder` | `review`。创建智能体和旧的单仓触发都按这个闭集决定 Runner。
- `gitea_username` 可空。空用户名不会被 Assign 匹配到（空用户名从不命中 `GetAgentByGiteaUsername`）。有用户名时，仍会走「一个 Agent 一个 Gitea 用户」的旧供给。
- 没有公开/私有字段，没有内置经典智能体种子，没有稳定的 trailer 邮箱。
- 同一 role 仍可建多个实例，用 `repos` 做仓库特化。

`role` 闭集和 `gitea_username` 会随旧触发一起退出产品定义。执行边界留在智能体上，由 Mission 选中的智能体带进 WorkItem，而不是留在 Gitea 账号上。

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

- **Mission** 是任务真相。目标上的键是 Project 里的一次任务，不是 `(repo, issue_id)`。字段含 `project_id`、`team_id`、`team_snapshot`、`status`、`current_node_key`、可选 `external_anchor`（只是指向某个外部 Issue 的链接，不是触发源）、预留的 `workflow_run_id`（给以后的持久工作流，当前不接 Laravel Go）。
- **MissionDocument** 是活文档。同一 `doc_key` 写入新版本时递增 `version`，旧的活跃版本 `is_active=0`。正文在 SQLite；`artifact_path` 预留给附件。P0/P1 的产物以 Markdown 为主，存在 Matea 内，不强制 commit 到业务仓。
- **WorkItem** 是某个节点在某个仓库上的交付。它指向一条现有 `store.Task`（`mission_id` / `node_run_id` / `work_item_id`）。写代码的安全边界仍是这条单仓 Task：一个草稿分支、一次校验、一个 PR。

`TeamID == 0` 的 Mission 在本分支仍可直接入队 `mission_analyze`，不固化流水线快照。这是工作台里的过渡调用，不是第二条产品，也不是 Gitea 触发入口。

以 `(repo, issue)` 为产品真相的 `WorkflowContext` **代码里仍在，待删除**。纯 Mission 任务（`MissionID > 0` 且 `IssueID == 0`，或空 `Repo`）已经不占用这套 Issue 阶段机。见 `isIssueWorkflowTask`。

### 3.5 Mission 状态机

状态集合 **本分支已落地但未发布**：`draft`、`running`、`waiting_approval`、`blocked`、`completed`、`failed`、`canceled`。流水线会把分析节点写成 `running`，人工门禁写成 `waiting_approval`，分仓失败写成 `blocked`，走完写成 `completed`。

**本分支已经拦住的路径：**

- `StartMission` / `EnqueueMissionAnalyze`：`running` 与 `waiting_approval` 直接拒绝。`completed` 默认拒绝，除非请求显式带 `force=true`。冲突返回 `MissionConflictError`，API 映射为 HTTP 409。
- `ApproveMissionNode` / `DispatchMissionWorkItems`：`completed` 默认拒绝，同样只有 `force=true` 能越过。
- `MissionDocSink`：Mission 已是 `completed` 或 `canceled` 时，只追加文档版本，不把状态刷回 `waiting_approval`；失败写回也不再改状态。
- `ResetMission`（`POST /api/missions/{id}/reset`）：回到 `draft`，并把当前 node run 与 work item 标成 `canceled`。

**还没有变成存储层不变量：**

- `store.UpdateMissionStatus` 仍是无条件 `UPDATE`。
- 批准接口若 body 里带了非 `completed` 的显式 `status`，会直接写库，不经过上述 guard。
- `force=true` 可以不经重置再次启动或派发已完成的 Mission。目标上，重跑应走显式重置。`force` 是本分支接口上的开口，不是常规产品入口。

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

图中没有 `completed --> waiting_approval`。写回路径已经按这条禁止。存储函数本身还没禁止任意状态对。

## 4. 请求流

### 4.1 工作台 Mission 流（目标入口；编排本分支已落地）

人在工作台的某个 Project 里创建 Mission（标题、Team 或智能体、初始文档），再启动。启动时固化 `team_snapshot`，然后按节点推进。没有 Gitea 入站事件。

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

和目标模型的差距（**已拍板尚未实现**）：节点仍可能靠 `role_hint` 选人；key 仍是模板里的字符串；项目 Git 成员、按仓 deploy key 和 `Co-authored-by` 还没接入这条流。状态门禁见第 3.5 节，存储层仍未收口。

跨仓只读发生在 `mission_analyze`（`MissionAnalyzeRunner`）：按 Project 的仓库列表浅克隆到 `repos/<owner>__<repo>`，挂上只读工具包，并注入项目记忆的只读检索。零仓库则只根据 Mission 文档和项目记忆写方案。分析结果进 `mission_documents`，不推分支。目标上，这次浅克隆用该 Project 的只读 deploy key。

分仓开发发生在 WorkItem：每条是独立的 `solve_issue`，上下文里带上 PRD 和 `shared_brief` 的摘录，`OutputSink` 为 `vcs`，走第 6 节的写任务内核。PR 描述应回链 Mission。默认不为每个子仓再镜像一张 Issue。

写回分流 **本分支已落地但未发布**：`OutputSink` 为 `vcs`（或空）时走 Gitea 评论/PR；为 `mission_doc` 时写入活文档并推进 Mission，不调用 Gitea 评论 API。

### 4.2 入站 Webhook 与 Assign（代码里仍在，待删除）

下面这条路径 **今天还能跑**。它不是目标架构，也不是要长期保留的兼容层。新的 Mission / WorkItem 不得再以它为产品入口。

v2 已去掉 Label 触发和 `routes` 表。代码里剩下的触发源是 Assign、PR Request Reviewer、评论里的 @提及，以及 `/dev`、`/reply`、`/force`、`/matea reset`。解析结果写入以 `(repo, issue_id)` 为键的 `WorkflowContext`。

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

待删除的代码路径：`internal/ingress/gitea` 的入站触发，`internal/workflow` 的 EventResolver、斜杠命令和 Issue 阶段机，以及 Dispatcher 里只为这条路径服务的 `HandleEvent`。旧路径仍挂在进程上时，入站请求仍必须验签。目标架构不再安装系统 Webhook，因此也不再为了触发去申请站点管理员权限。

Resolver 与 task type 是旧路径的行为，列在这里便于删除时对照：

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

这条路径自己的阶段是 `idle → analyzing → analyzed → developing → reviewing → done`。它只描述一个 `(repo, issue_id)`。L1 是结构性硬拒绝，`/force` 绕不过。L2 是可配置的流程门禁（预设 `free` / `standard` / `strict`）。L3 只在评论里建议下一步。这些门禁随 `WorkflowContext` 一起删除，不迁进 Mission。Mission 的人工门禁是 Team 节点 `human_gate`。

旧路径里，coder 的 Session 工作区留在 `{workspace}/sessions/...`。WorkItem 不继承这套 Issue Session；单仓执行留下的是 Task、沙箱和草稿分支。

同一条旧路径还包含：创建 Agent 时用 `gitea.admin_token` 自动建同名用户、签发 Token、加协作者（`gitea.auto_provision`，默认仍为 true）。这是待删除的供给，不是项目 Git 成员的实现。

## 5. 项目 Git 身份：公钥推分支，Token 只调 API

这一节是目标架构。代码尚未改为按 Project 持有一把身份。

```mermaid
flowchart LR
    Member[ProjectGitMember]
    Key[DeployKey]
    Token[RepoUserToken]
    Git[GitPush]
    API[PullRequestAPI]

    Member --> Key
    Member --> Token
    Key -->|"SSH 推分支"| Git
    Token -->|"write:repository 与 write:issue"| API
```

分工：

| 凭据 | 谁持有 | 用来做什么 | 不用来做什么 |
|---|---|---|---|
| 项目 Git 成员的 deploy key | 该 Project；按仓一把，权限按仓给 | 只读仓浅克隆；要提 PR 的仓 push 草稿分支 | 不能调用 Gitea 的 PR / 评论 API |
| 项目 Git 成员自己的用户 Token | 只放在 Matea 进程内，范围限于相关仓库 | 开 PR、写审查评论。范围是 `write:repository` 与 `write:issue` | 不是站点管理员密钥；不建用户、不加协作者、不装系统 Webhook |
| 管理员 Token `gitea.admin_token` | 代码里仍被旧供给和任务级钥匙签发使用 | 无目标用途 | 目标架构不再需要它 |

因此：**不能写成「完全零 Token 也能开 PR」。** 只有 deploy key 时，可以 clone 和 push；PR 和评论仍然要项目成员在相关仓库上的用户 Token。只读仓可以只有读钥匙、没有这枚 Token。要提 PR 的仓两样都要：写钥匙负责推分支，Token 负责开 PR。

作者记录：

- Committer 是项目 Git 成员。
- 智能体写在 trailer 里，例如 `Co-authored-by: 全栈研发工程师 <稳定邮箱>`。名称用智能体显示名，邮箱在该智能体上稳定。
- 项目内所有智能体共用同一个 Committer。审历史时靠 trailer 看出是哪一个智能体，不靠 Gitea 上的机器人账号。

Hub 若仍自己 push，只能拿到该仓允许推送的 deploy key，拿不到管理员凭据，也拿不到项目成员的用户 Token。开 PR 仍由 Matea 用这枚 Token 完成。草稿分支校验不因「大家共用一把钥匙」而放松：Gitea deploy key 没有分支粒度，分支是否合法仍由 Matea 在 fetch 之后判定（第 6.4 节）。

## 6. 执行内核

本节里的沙箱、循环、工具、Hub 契约和草稿分支校验 **保留并收紧**。它们已经在代码里。Mission 的 WorkItem 是这些内核的调用方。要换掉的是入站触发和凭据供给，不是这套执行。

内核保持纯 Go，不依赖 Web 框架。默认后端是 **builtin**。`hub-*` 是可选路径。Hub 要额外进程，并遵守下面的信任模型。

### 6.1 Runner 与 Agent Loop

`RunnerFactory` 按 **task type** 选择 Runner。目标上，task type 由 Mission 节点和 WorkItem 决定。今天有一部分 task type 仍由第 4.2 节的旧 Resolver 决定，那部分调用会随旧路径删除；Runner 实现留下，给 WorkItem 和 `mission_analyze` 用。

| task type | Runner | 行为摘要 |
|---|---|---|
| `analyze_issue` | AnalyzeRunner | 单仓只读分析。旧 Assign 路径的调用待删除；只读循环本身可继续服务 WorkItem 之前的阅读 |
| `review_pr` | ReviewRunner | 取 PR diff，LLM 审查，结果是评论 |
| `reply_comment` | InteractionRunner | 旧的 Issue 评论回复。产品入口待删除 |
| `solve_issue` / `fix_bug` | 写任务 | 沙箱或 Hub + git。有变更则 commit / push，再由 Matea 开 PR。WorkItem 复用 `solve_issue` |
| `mission_analyze` | MissionAnalyzeRunner | **本分支**：只读多仓 + 活文档写回 |

builtin 的多轮循环在 `internal/agent`：把消息和工具定义交给 LLM；有 tool call 就在沙箱里执行并追加结果；没有 tool call 就结束。迭代有上限（量级约 20 轮，具体以 Loop 配置为准）。

默认工具都限制在工作区路径内：`read_file`、`write_file`、`list_files`、`search_code`、`rg`、`run_command`、`apply_diff`、`tree`、`git_log`、`git_blame`，另加 MCP 与 Skills。分析任务使用更窄的只读 ToolPack。项目记忆工具只有检索和阅读，没有写入（见第 7 节）。

工具调用走 OpenAI 兼容的 function calling（DeepSeek、Qwen、Ollama 等经 `OpenAICompatibleProvider`）。部分兼容网关会把 `content` 做成字符串或分段数组；客户端按两种都读。Anthropic 适配器做对话补全，请求体没有工具字段，不走这套工具循环。`response_format` 只在目标供应商明确支持时才发送：不认识该字段的网关会返回空 body。

Prompt 优先级仍是：DB 中激活的 `prompt_history` → Agent 自己的 `system_prompt` → 配置模板 → 内置模板。

### 6.2 沙箱

沙箱不是 Docker。它是目录隔离加命令白名单（git、go、python、node，以及 cat、ls、grep、rg 等），加路径检查、单命令超时（默认 5 分钟）、任务超时、输出上限（默认 1MB）和 SQLite 审计（`operation_logs`）。

- 无 Session 时工作区是 `baseDir/task_{id}`。
- Mission 只读分析：独立工作区里的多仓浅克隆，用于阅读；不在这里做跨仓合并提交。
- 分支名强制 `matea/` 前缀。Hub 草稿分支是 `matea/hub-{taskID}`。
- 旧的 Issue Session 目录 `{workspace}/sessions/...` 属于第 4.2 节，随该路径删除。WorkItem 不把 Issue Session 当成产品状态。

这个边界够用的前提是命令来自白名单、路径出不了工作区。它没有内核级隔离，不适合运行不可信的任意代码。

### 6.3 HubBackend

`HubBackend`（`internal/agents`）把执行收成同一异步契约：`Submit` 尽快返回可持久化的 `Handle`，调用方 `Poll` 直到终态，`Cancel` 尽力停止。builtin 也实现该接口；同步实现可以在 `Submit` 里跑完，但调用方不能假设一定同步。

`Handle` 落在 `hub_handles`。进程重启后重接仍存活的远程 run。已有非终态 Handle 时，写任务只 `Poll` 原 session，不再建第二个。没有 Handle 的孤儿 running 任务会被标失败，避免空 PR。

| 后端 | 位置 | 说明 |
|---|---|---|
| `builtin` | 默认，执行内核保留 | Matea 进程内 Loop + 沙箱。LLM 读 `llm.providers`。 |
| `hub-opencode` | 可选，执行内核保留 | 分析 / 审查 / 回复 / 写任务。Hub 自管模型；写任务走 `git_sync`。 |
| `hub-hermes` | 可选，执行内核保留 | Hermes Runs API，与 OpenCode 同一套 `git_sync` 契约。 |
| 其它 `hub-*` 名字 | 未实现 | 未知名字必须报错，禁止静默落到 builtin。 |

非写任务两条轨互斥：解析到已配置的 Hub 就 `Submit`/`Poll`，否则走内置 Runner。写任务同样二选一，见下节。审查和回复 Runner 可以留下；驱动它们的入站评论事件属于待删除的旧路径。

### 6.4 git_sync 与草稿分支校验（写任务）

Hub 写任务的工作区传输只有 `git_sync`。契约是 Prepare → Approve → Cleanup（`WorkspaceTransport`）。

**目标上谁握有密钥：** Prepare 把该仓库的 **项目写 deploy key** 交给 Hub，只够它 push 这一次允许的草稿分支。管理员 Token 不进 Hub。项目成员的用户 Token 也不进 Hub。Matea fetch 回来做校验，通过后用项目成员 Token 开 PR，并在终态回收多发的钥匙。

**代码里仍在的供给（待替换，不是目标）：** Prepare 经 Gitea 管理员客户端签发 **任务级** 读写 deploy key。builtin 写任务则用 **该 Agent 自己的托管凭据** 在沙箱里 clone / commit / push。两条都依赖「每 Agent 一个 Gitea 用户」或 `gitea.admin_token`。校验规则不跟着这两条供给一起删。

`GitSyncInfo` 的约束包括：`CloneURL`、`PrivateKey`、唯一可推的 `DraftBranch`（`matea/hub-{taskID}`）、`BaseBranch`、`BaseHEAD`、续作锚点 `AnchorHEAD`（空则用 `BaseHEAD`）、`RequiredFooter`（`matea-task-id: {taskID}`）、`HubPush: true`。目标上，commit message 再增加第 5 节的 `Co-authored-by`；`matea-task-id` 仍然是校验用的 footer，不是作者身份。

**Approve 时的四要素**（对 fetch 回来的证据，不信任 Hub 的自述）：

1. **分支独占。** Hub 推送的必须是 `matea/hub-{taskID}`。deploy key 没有分支粒度，所有权靠应用层校验，并与 `hub_handles` 的 task id 对齐。共用项目钥匙之后，这条校验更不能省。
2. **起点锚定。** 锚点（续作用 Session 的 `LastHead`，否则用 Prepare 时的 `BaseHEAD`）必须是 draft head 的祖先。base 分支自 Prepare 以来若漂移，任务失败并告警，不自动 rebase。
3. **footer。** 锚点到 DraftHEAD 之间每个新 commit 都带 `matea-task-id: {taskID}`。续作只签署自己的 commit。
4. **diff 白名单。** 变更路径对照内置拒绝规则和该后端的 `allowed/denied_paths`。违规是 `DiffPolicyViolationError`。

通过之后 Matea 开 PR。任务到达终态就删这次多发的 deploy key（删除可重试）。Executor 约每 10 分钟扫一次孤儿 key，带约 30 分钟宽限，避免误删在途任务。项目长期登记在仓库上的那把身份钥匙不是孤儿任务钥匙，不在这轮清扫里删除。

健康检查失败在 Prepare 之前就让任务失败。配置里过时的 `allow_fallback_builtin` **不被 git_sync 接受**：静默改走 builtin，会换成另一套凭据代 push。

builtin 写任务的目标同样是：沙箱里用项目写 deploy key clone / commit / push，Committer 为项目 Git 成员，trailer 写明智能体；PR 由 Matea 用项目成员 Token 打开。选了 Hub 就不能在失败时悄悄换成 builtin。

### 6.5 出站通知

`deliver` 是可选 HTTP 回调，不是 IM，也不是入站 Webhook。Hub 若在结果里要求投递而没有配置 `deliverClient`，记为配置错误。builtin 未配置 `webhook_url` 时直接跳过。单次任务至多投递一次。

## 7. 记忆与文档真相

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
| L1 工作记忆 | 一次节点里的对话、工具输出、草稿工作区。节点结束后归档，不直接晋升为项目事实。 | 载体在执行内核里（任务对话、沙箱）。按 Issue 存活的 Session 属于待删除的旧路径。 |
| L2 Mission 文档 | 同一次 Mission 内跨节点共享的 PRD、架构、契约、报告。版本化，人可改。 | **本分支已落地但未发布**（`mission_documents`）。 |
| L3 Project 共享记忆 | 跨 Mission 的项目 Wiki。分区 `core` / `procedural` / `episodic` / `artifacts`。正文是 Markdown。 | 表、FTS5、替代链、整理员 **本分支已落地但未发布**。按代码锚点做周期 lint **已拍板尚未实现**。 |
| L4 个人跨端记忆 | 例如 omem：个人在 Cursor / Claude Code 等客户端之间的私有记忆。 | **边界，不在 Matea 进程内。** 不做成 Matea 的表。以后可以只读引用，不把项目机密写进个人库。 |

L3 的四块分区：

| 分区 | 内容 | 演化 |
|---|---|---|
| `core` | 架构事实、多仓契约、术语、决策 | 不靠时间衰减。变更用替代链，不物理删除。 |
| `procedural` | 构建、测试、环境、审查红线 | 长期有效，按智能体注入摘要。 |
| `episodic` | 需求变更、功能摘要、历史 Mission 结论 | 带时间线，检索看现行版本。 |
| `artifacts` | 产物的元数据：版本、路径、验收状态 | 大文件本体在文件存储；这一层只存索引。对象存储是云托管以后的事，自部署用本地路径。 |

检索 **本分支** 使用 SQLite FTS5。中文用二元组 token 补 `unicode61`，不引入独立向量库。`stale` 默认不进结果；显式包含时降权。字段上已有 `valid_from` / `valid_to` / `superseded_by`、`confidence`、`pinned`、`source_refs`。

写入规则：

- 业务 Agent 只有 `project_memory_search`、`project_memory_read`、`project_memory_history`。
- Mission 里程碑由后台整理员（`MemoryConsolidator`）产出 ADD / SUPERSEDE / MERGE 提案。自动入库置信度封顶 0.80；人确认后到 0.90。`pinned` 条目拒绝自动覆盖。模型输出若包在 markdown fence 里，或只给了一个对象而不是数组，解析侧先抽出 JSON 再反序列化；不认识 `response_format` 的网关不发送该字段，避免空 body。
- 专家团并行期间即使将来存在，也只写 L2，不直接改 L3。

长文档不整篇塞进每一次 LLM 调用：注入摘要，正文由只读工具按需取。这是本分支分析 Runner 的方向；摘录仍有长度上限，完整的预算器还不是独立子系统。

旧的 `memories` 表（按 repo + issue 的扁平 KV，如 `analysis_summary`）**代码里仍在**，只服务第 4.2 节的单 Issue 记忆。它不是 L3，随旧路径删除，不迁成项目记忆的另一种真相。

## 8. 部署与开源 / 托管边界

### 8.1 自部署（已在代码里）

面向愿意自己跑进程的个人和小团队：

- Go 静态二进制（`CGO_ENABLED=0`；SQLite 用纯 Go 的 `modernc.org/sqlite`）。
- 数据库 SQLite WAL，单写者。
- 管理面静态资源嵌进二进制。不配 Redis、不配 Reverb、不配独立向量库就能跑 builtin。
- 配置：`config.yaml`（支持 `${VAR}`）＜ 数据库 `system_config` 覆盖 ＜ 代码默认值。无配置文件时首次启动写最小 bootstrap。
- 密钥不进仓库。生产必须改默认管理员密码和 `auth.jwt_secret`。
- 旧入站 Webhook 还挂在进程上时，到达的请求仍必须验签。目标部署不为触发去安装系统 Webhook，也不配置 `gitea.admin_token`。要开 PR 的 Project 只配置该项目成员的仓库级 Token。

Hub 是可选的额外进程，不是自部署的必选项。

### 8.2 云端托管（已拍板尚未实现）

云托管是以后的产品形态，不是另一套领域模型。租户、配额、对象存储上的附件、控制面都还没有。文档和代码里出现的 `artifact_path`、本地 `data/` 目录，都是单机存储，不是多租户对象存储。

开源定位不变：小团队和个人可以完整自部署。托管只是同一套 Project / Team / Mission / 项目 Git 成员的运营方式，不把单二进制路径拆掉。

### 8.3 Laravel Go 与前端底座

**已拍板：现在不换底座。** P1 在现有标准库 `net/http` + SQLite 上把研发流跑稳。Laravel Go 是 P1 稳定之后的底座和 UI 选项，单独决策，不是本分支的任务。

[Laravel Go](https://go.laravel.com) 当前是 0.x，要求 **Go 1.27+**。本仓库 `go.mod` 为 **Go 1.26.3**，依赖里没有 Laravel Go。它的 Durable Workflow 适合「人几天后才来审批」这种挂起，和 Mission 的 `waiting_approval` 同形。Broadcasting 依赖外部 Reverb；若把它变成必选，就破坏第 8.1 节的零外部依赖。所以即使将来采用，自部署也必须能关掉 Broadcasting，继续单进程 + SQLite。

前端：现有 Vue 3 + Element Plus 只是管理面。后期交互若改用 Laravel Go 推荐的 Inertia，不必把今天的路由表写成领域 API 的形状。程序化调用仍保留普通 HTTP。入站 Gitea Webhook 不在目标入口里。

内核约束（现在就要遵守，换底座时也不放宽）：

- `internal/agent`、`internal/agents`、`internal/sandbox`、`internal/llm`、`internal/vcs` 不 import 任何 Web 框架。
- 上述包在 `internal/` 中，外部 module 无法引用。Laravel 外壳若出现，应作为本 module 的适配层调用它们，而不是把内核耦进框架类型。

## 9. 进化顺序

按「先让工作台里的研发流在现有底座上跑稳，再删掉旧入口和旧账号供给」排序。

**执行内核，保留并收紧（已在代码里）**

- builtin Agent Loop、沙箱、工具、OpenAI 兼容 LLM。
- 可选 `hub-opencode` / `hub-hermes`，以及草稿分支四要素校验。
- Matea 开 PR、写评论；Hub 不持有管理员凭据。
- 单二进制 + SQLite 自部署。
- 单仓 Task 作为 WorkItem 的执行单位（一个草稿分支、一个 PR）。

**代码里仍在，待删除**

- 入站 Webhook 触发，Assign / @提及 / 斜杠命令，EventResolver。
- 以 `(repo, issue)` 为产品真相的 `WorkflowContext`、Issue Session、L1/L2/L3。
- 每 Agent 一个 Gitea 用户，`gitea.auto_provision`，`gitea.admin_token` 自动建用户、加协作者、签发任务级钥匙。
- 按 repo + issue 的扁平 `memories` 表。

**本分支已落地但未发布**

- `VCSProvider` 接口与 Gitea 适配器；Project（0..N 仓）。
- Mission、版本化文档、WorkItem、`team_snapshot`。
- 三段式研发流预设：只读分析 → 人工门禁 → 分仓各开一条写任务。
- `OutputSink`：`mission_doc` 与 `vcs`。
- 项目记忆表、FTS5、置信度与置顶保护、后台整理提案；分析任务上的只读记忆工具。整理员能解析 fence 和非数组 JSON。
- Mission 启动 / 派发默认拒绝已完成任务被再次操作；写回不再把 `completed` / `canceled` 刷回待审批；显式重置回到 `draft`。存储层更新仍无条件，`force=true` 仍是开口。

**已拍板尚未实现**

- 每 Project 一个 Git 成员：按仓 deploy key（只读或可写），仓库范围的用户 Token（`write:repository` + `write:issue`），Committer 为项目成员，`Co-authored-by` 标明智能体。
- 智能体与角色二合一，公开/私有，以及六类内置经典智能体。
- Team 节点只选智能体；节点 key 自动生成；业务分类只留「默认」加用户自定义统计项。
- 删掉第 4.2 节的旧入口和旧账号供给（上面「待删除」清单）。在删除完成之前，文档和代码都不得把它写成仍要长期保留的产品路径。
- GitHub / Gitee / GitLab 适配器。
- 按 `source_refs` 周期把过期记忆标 `stale` 的 lint。
- 专家团节点的真正执行（今天只有 `swarm_group` 常量）。
- 把 Mission 状态不变量下推到 `UpdateMissionStatus`，并收掉批准接口的显式 status 直写。
- Laravel Go 换底座，以及用 Inertia 重构管理面。排在 P1 研发流稳定之后，单独决策。
- 云托管的多租户和对象存储。

P1 的完成标准是：在现有标准库上，一条跨仓 Mission 能从文档走到分仓 PR，并且写任务仍遵守第 6.4 节。达到这个标准之前不启动换底座，也不把旧 Assign 路径再做成一层正式产品。

## 10. 与代码包的对照

`github.com/jeeinn/matea` 是单一 module。下表的「本分支」都还在 `feat/mission-workbench` 上，没有单独发布。

| 包 | 标记 | 职责 |
|---|---|---|
| `internal/ingress/gitea` | 代码里仍在，待删除 | Gitea 入站 Webhook：验签、去重、解析、`Intent`。目标架构不再以它为入口。 |
| `internal/workflow` | 代码里仍在，待删除 | 单仓 EventResolver、`(repo, issue)` 阶段机、L1/L2/L3、Issue Session。 |
| `internal/dispatcher` | 执行内核保留；Mission 为本分支；`HandleEvent` 待删除 | 队列、Executor、写回。本分支增加 Mission 流水线、状态门禁、`OutputSink`、`MissionDocSink`、记忆整理。 |
| `internal/agents` | 执行内核保留；自动供给待删除 | Runner、Hub、`git_sync` 校验。`MissionAnalyzeRunner` 为本分支。`EnsureGiteaAccount` 与管理员签发任务钥匙属于旧供给。 |
| `internal/agent` | 执行内核保留 | Tool-Use 循环与工具注册。项目记忆三个只读工具是本分支加上的。 |
| `internal/sandbox` | 执行内核保留 | 目录沙箱、Git 封装、审计。 |
| `internal/llm` | 执行内核保留 | Provider 注册表、OpenAI 兼容客户端、Anthropic 对话客户端、限流。兼容网关的分段 `content` 与空 body 在本分支处理。 |
| `internal/gitea` | 代码里仍在；管理员 API 待删除 | Gitea HTTP API。目标上只保留仓库级 PR、评论和 deploy key 所需的调用，不再为站点管理员建用户。 |
| `internal/vcs` | 本分支新增，仍在演进 | `Provider` 最小契约（仓库只读、PR、评论、deploy key）。已实现 Gitea。`github` / `gitee` / `gitlab` 只是常量。项目级身份还没放进这个接口。 |
| `internal/store` | 执行内核的表保留；工作台表为本分支 | SQLite 迁移与 CRUD。本分支增加 projects、teams、missions、documents、work items、project_memories、整理提案。尚无项目 Git 成员表。 |
| `internal/mcp` | 执行内核保留 | MCP 客户端与注册。 |
| `internal/api`、`internal/auth`、`internal/config` | 管理面；工作台 handler 为本分支 | 管理 HTTP、JWT、YAML 与热更新。`gitea.admin_token` 仍可配置，目标部署不再依赖它。 |
| `web/` | 当前管理面 | Vue 3 工作台。可以整体换成 Inertia，而不改内核包。 |

测试仍按这个边界拆：需要内存 SQLite、HTTP 和 Mock 的放 `tests/integration/`；其余放对应包的 `*_test.go`。Mission 流水线、状态门禁和整理员 JSON 解析的包内测试在 `internal/dispatcher`、`internal/api` 与 `internal/llm`。它们覆盖的是本分支行为。旧 Webhook 集成测试覆盖的是待删除路径还在时的行为，不是目标契约。
