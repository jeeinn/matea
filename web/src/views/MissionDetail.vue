<template>
  <div class="mission-detail" v-if="mission">
    <!-- 顶部状态与操作栏 -->
    <el-card class="mb-16">
      <div class="detail-head">
        <div>
          <div class="title-row">
            <el-button size="small" link @click="router.push('/')">← 返回看板</el-button>
            <h2 class="mission-h2">#{{ mission.id }} {{ mission.title }}</h2>
            <el-tag :type="statusType(mission.status)" effect="dark">{{ statusLabel(mission.status) }}</el-tag>
            <el-tag v-if="mission.current_node_key" effect="plain">阶段：{{ mission.current_node_key }}</el-tag>
            <el-tag v-if="teamSnapshot?.team_name" type="success" effect="plain">Team：{{ teamSnapshot.team_name }}</el-tag>
            <el-tag v-else-if="mission.team_id > 0" type="success" effect="plain">Team #{{ mission.team_id }}</el-tag>
          </div>
          <div class="meta-row">
            <span>所属项目：<strong>{{ project?.name || `#${mission.project_id}` }}</strong></span>
            <span v-if="repos.length > 0" class="repo-badges">
              关联仓库：
              <el-tag v-for="r in repos" :key="r.id" size="small" type="info" class="mr-4">
                {{ r.repo_full_name }}<span v-if="r.role_tag"> ({{ r.role_tag }})</span>
              </el-tag>
            </span>
            <span v-else class="text-muted">纯知识/内容型项目（无代码仓）</span>
          </div>
        </div>
        <div class="actions-row">
          <el-button size="small" @click="loadDetail">刷新</el-button>
          <el-button
            v-if="mission.status === 'completed'"
            size="small"
            type="primary"
            :loading="resetting"
            @click="resetMission"
          >
            重新开启（重置为草稿）
          </el-button>
          <template v-else>
            <el-button
              v-if="mission.team_id > 0 && mission.status === 'draft'"
              size="small"
              type="primary"
              :loading="starting"
              @click="startTeamPipeline"
            >
              启动研发流
            </el-button>
            <el-tooltip :disabled="!analyzeLockedReason" :content="analyzeLockedReason" placement="top">
              <span class="action-tip">
                <el-button
                  size="small"
                  :type="mission.team_id > 0 ? 'default' : 'primary'"
                  :disabled="!!analyzeLockedReason"
                  @click="showAnalyzeDialog = true"
                >
                  发起跨仓分析
                </el-button>
              </span>
            </el-tooltip>
            <el-button
              v-if="mission.status === 'waiting_approval'"
              size="small"
              type="success"
              :loading="approving"
              @click="approveMission"
            >
              {{ hasPipeline ? '放行审批节点' : '审批通过并完成' }}
            </el-button>
            <el-tooltip :disabled="!dispatchLockedReason" :content="dispatchLockedReason" placement="top">
              <span class="action-tip">
                <el-button size="small" type="warning" plain :disabled="!!dispatchLockedReason" @click="openDispatchWorkItems">派发分仓研发</el-button>
              </span>
            </el-tooltip>
          </template>
          <el-button size="small" type="success" plain :loading="consolidating" @click="triggerConsolidation">
            触发记忆整理
          </el-button>
        </div>
      </div>
    </el-card>

    <!-- 研发流节点时间线 -->
    <el-card class="mb-16">
      <template #header>
        <div class="card-header">
          <span>研发流节点时间线（Node Runs）</span>
          <span class="text-muted">共 {{ nodeRuns.length }} 个节点执行记录</span>
        </div>
      </template>
      <el-empty v-if="nodeRuns.length === 0" :image-size="56" description="尚未启动研发流节点（绑定 Team 并点击「启动研发流」自动生成时间线）" />
      <el-timeline v-else class="node-timeline">
        <el-timeline-item
          v-for="nr in nodeRuns"
          :key="nr.id"
          :type="nodeRunTimelineType(nr.status)"
          :timestamp="formatDate(nr.finished_at || nr.started_at)"
        >
          <div class="node-run-row">
            <div class="node-run-title">
              <strong>{{ nr.node_key }}</strong>
              <el-tag size="small" effect="plain">{{ nodeTypeLabel(nr.node_type) }}</el-tag>
              <el-tag size="small" :type="nodeRunTagType(nr.status)">{{ nodeRunStatusLabel(nr.status) }}</el-tag>
            </div>
            <div v-if="nr.summary" class="node-run-summary">{{ nr.summary }}</div>
            <el-alert v-if="nr.error" :title="nr.error" type="error" :closable="false" class="mt-8" />
          </div>
        </el-timeline-item>
      </el-timeline>
    </el-card>

    <!-- 分仓交付面板 -->
    <el-card class="mb-16">
      <template #header>
        <div class="card-header">
          <span>分仓交付面板（Work Items）</span>
          <div class="actions-row">
            <span class="text-muted">共 {{ workItems.length }} 个子仓交付</span>
            <el-tooltip :disabled="!dispatchLockedReason" :content="dispatchLockedReason" placement="top">
              <span class="action-tip">
                <el-button size="small" type="primary" plain :disabled="!!dispatchLockedReason" @click="openDispatchWorkItems">派发分仓研发</el-button>
              </span>
            </el-tooltip>
          </div>
        </div>
      </template>
      <el-empty v-if="workItems.length === 0" :image-size="56" description="暂无分仓交付项，审批放行契约门禁或点击「派发分仓研发」生成各仓 PR 任务" />
      <el-table v-else :data="workItems" size="small" style="width: 100%">
        <el-table-column prop="repo" label="目标仓库" width="190">
          <template #default="{ row }">
            <code>{{ row.repo }}</code>
          </template>
        </el-table-column>
        <el-table-column prop="intent" label="交付意图" min-width="220" />
        <el-table-column label="执行 Agent" width="140">
          <template #default="{ row }">
            <span>{{ agentNameById(row.agent_id) }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="status" label="状态" width="110">
          <template #default="{ row }">
            <el-tag size="small" :type="workItemStatusType(row.status)">{{ workItemStatusLabel(row.status) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="PR / Task" width="170">
          <template #default="{ row }">
            <a v-if="row.pr_url && row.pr_number > 0" :href="row.pr_url" target="_blank" rel="noopener noreferrer" class="pr-link">
              PR #{{ row.pr_number }}
            </a>
            <el-tag v-else-if="row.pr_number > 0" size="small" type="success">PR #{{ row.pr_number }}</el-tag>
            <span v-else class="text-muted">Task #{{ row.task_id || '-' }}</span>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-row :gutter="16">
      <!-- 左侧：Mission 活文档工作区 -->
      <el-col :span="15">
        <el-card>
          <template #header>
            <div class="card-header">
              <span>Mission 活文档（PRD / 架构方案 / 契约）</span>
              <el-button size="small" type="primary" plain @click="openNewDoc">新建 / 更新文档</el-button>
            </div>
          </template>

          <el-empty v-if="documents.length === 0" description="暂无文档，请新建 PRD 或直接发起分析" />
          <el-tabs v-else v-model="activeDocKey" type="card">
            <el-tab-pane
              v-for="doc in documents"
              :key="doc.doc_key"
              :label="`${doc.title} (v${doc.version})`"
              :name="doc.doc_key"
            >
              <div class="doc-toolbar">
                <div class="doc-meta">
                  <el-tag size="small">{{ doc.doc_type }}</el-tag>
                  <code>{{ doc.doc_key }}</code>
                  <span>作者：{{ doc.author_type === 'agent' ? 'Agent' : '人工' }}</span>
                </div>
                <div>
                  <el-button size="small" link type="primary" @click="editDoc(doc)">编辑新版本</el-button>
                  <el-button size="small" link @click="viewDocVersions(doc.doc_key)">历史版本</el-button>
                </div>
              </div>
              <pre class="doc-body">{{ doc.content_md }}</pre>
            </el-tab-pane>
          </el-tabs>
        </el-card>
      </el-col>

      <!-- 右侧：执行任务记录 & 记忆整理批次 -->
      <el-col :span="9">
        <el-card class="mb-16">
          <template #header>
            <div class="card-header">
              <span>执行任务记录</span>
              <span class="text-muted">共 {{ tasks.length }} 条</span>
            </div>
          </template>
          <el-empty v-if="tasks.length === 0" :image-size="48" description="尚未触发 Agent 执行" />
          <div v-else class="task-list">
            <el-card v-for="t in tasks" :key="t.id" shadow="never" class="task-card">
              <div class="task-head">
                <strong>Task #{{ t.id }} ({{ t.task_type }})</strong>
                <el-tag size="small" :type="taskStatusType(t.status)">{{ t.status }}</el-tag>
              </div>
              <div class="task-sub">
                写回通道：<code>{{ t.output_sink || 'vcs' }}</code>
                <span v-if="t.repo"> · <code>{{ t.repo }}</code></span>
              </div>
              <el-alert v-if="t.error" :title="t.error" type="error" :closable="false" class="mt-8" />
            </el-card>
          </div>
        </el-card>

        <el-card>
          <template #header>
            <div class="card-header">
              <span>记忆整理提案（Consolidator）</span>
              <el-button size="small" link type="primary" @click="router.push('/projects')">去项目审核 →</el-button>
            </div>
          </template>
          <el-empty v-if="consolidations.length === 0" :image-size="48" description="暂无提案，Mission 完成时将自动触发，也可点击「触发记忆整理」" />
          <div v-else class="task-list">
            <div v-for="c in consolidations" :key="c.id" class="consolidation-mini">
              <div class="task-head">
                <strong>批次 #{{ c.id }}</strong>
                <el-tag size="small" :type="consolidationTagType(c.status)">{{ c.status }}</el-tag>
              </div>
              <div class="task-sub">{{ parseProposalCount(c.proposals) }} 条共享记忆提案</div>
            </div>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <!-- 发起跨仓分析弹窗 -->
    <el-dialog v-model="showAnalyzeDialog" title="发起跨仓只读分析 / 启动流程" width="520px">
      <el-form :model="analyzeForm" label-width="100px">
        <el-form-item label="选择 Agent" :required="mission.team_id === 0">
          <el-select v-model="analyzeForm.agent_id" clearable placeholder="选择负责分析的 Agent（Team 模式可留空）" style="width: 100%">
            <el-option v-for="a in agents" :key="a.id" :label="`${a.name} (${a.role} / ${a.model})`" :value="a.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="附加要求">
          <el-input v-model="analyzeForm.extra_prompt" type="textarea" :rows="4" placeholder="例如：重点核查前后端登录态接口字段对齐与回归测试清单" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showAnalyzeDialog = false">取消</el-button>
        <el-button type="primary" :loading="starting" @click="submitStartAnalyze">启动执行</el-button>
      </template>
    </el-dialog>

    <!-- 派发分仓研发弹窗 -->
    <el-dialog v-model="showDispatchDialog" title="派发分仓并行开发任务（提 PR）" width="700px">
      <div class="mb-12">
        <el-button size="small" @click="addWorkItemDraft">+ 添加子仓任务</el-button>
      </div>
      <el-table :data="dispatchDrafts" size="small" style="width: 100%">
        <el-table-column label="目标仓库 (owner/repo)" width="200">
          <template #default="{ row }">
            <el-input v-model="row.repo" size="small" placeholder="acme/be-api" />
          </template>
        </el-table-column>
        <el-table-column label="执行 Agent" width="170">
          <template #default="{ row }">
            <el-select v-model="row.agent_id" size="small" placeholder="自动匹配">
              <el-option v-for="a in agents" :key="a.id" :label="`${a.name} (${a.role})`" :value="a.id" />
            </el-select>
          </template>
        </el-table-column>
        <el-table-column label="目标意图">
          <template #default="{ row }">
            <el-input v-model="row.intent" size="small" placeholder="描述本仓需实现的功能变更" />
          </template>
        </el-table-column>
        <el-table-column label="操作" width="60">
          <template #default="{ $index }">
            <el-button size="small" link type="danger" @click="dispatchDrafts.splice($index, 1)">删</el-button>
          </template>
        </el-table-column>
      </el-table>
      <template #footer>
        <el-button @click="showDispatchDialog = false">取消</el-button>
        <el-button type="primary" :loading="dispatching" @click="submitDispatchWorkItems">确认派发</el-button>
      </template>
    </el-dialog>

    <!-- 新建/编辑文档弹窗 -->
    <el-dialog v-model="showDocDialog" title="保存 Mission 文档" width="640px">
      <el-form :model="docForm" label-width="90px">
        <el-form-item label="Doc Key" required>
          <el-input v-model="docForm.doc_key" placeholder="如 prd / architecture / contract / acceptance" />
        </el-form-item>
        <el-form-item label="文档类型" required>
          <el-select v-model="docForm.doc_type" style="width: 100%">
            <el-option label="prd（需求文档）" value="prd" />
            <el-option label="architecture（架构方案）" value="architecture" />
            <el-option label="contract（接口契约）" value="contract" />
            <el-option label="acceptance（验收标准）" value="acceptance" />
            <el-option label="report（调研/分析报告）" value="report" />
          </el-select>
        </el-form-item>
        <el-form-item label="标题" required>
          <el-input v-model="docForm.title" />
        </el-form-item>
        <el-form-item label="内容 (MD)" required>
          <el-input v-model="docForm.content_md" type="textarea" :rows="10" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showDocDialog = false">取消</el-button>
        <el-button type="primary" @click="submitDoc">保存新版本</el-button>
      </template>
    </el-dialog>

    <!-- 文档历史版本弹窗 -->
    <el-dialog v-model="showVerDialog" :title="`文档历史版本：${verDocKey}`" width="640px">
      <el-timeline>
        <el-timeline-item v-for="v in docVersions" :key="v.id" :timestamp="`v${v.version} · ${v.author_type}`">
          <strong>{{ v.title }}</strong>
          <pre class="doc-body">{{ v.content_md }}</pre>
        </el-timeline-item>
      </el-timeline>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '../api'

const route = useRoute()
const router = useRouter()

const mission = ref(null)
const project = ref(null)
const repos = ref([])
const documents = ref([])
const tasks = ref([])
const nodeRuns = ref([])
const workItems = ref([])
const consolidations = ref([])
const agents = ref([])
const activeDocKey = ref('')

const showAnalyzeDialog = ref(false)
const starting = ref(false)
const approving = ref(false)
const resetting = ref(false)
const consolidating = ref(false)
const analyzeForm = ref({ agent_id: null, extra_prompt: '' })

const showDispatchDialog = ref(false)
const dispatching = ref(false)
const dispatchDrafts = ref([])

const showDocDialog = ref(false)
const docForm = ref({ doc_key: 'prd', doc_type: 'prd', title: '', content_md: '' })
const showVerDialog = ref(false)
const verDocKey = ref('')
const docVersions = ref([])

const teamSnapshot = computed(() => {
  try {
    const raw = mission.value?.team_snapshot
    if (!raw || raw === '{}') return null
    return JSON.parse(raw)
  } catch {
    return null
  }
})

const hasPipeline = computed(() => !!(teamSnapshot.value?.nodes?.length > 0))

const busyReason = '当前 Mission 正在执行或待审批，请先完成或重置'
const completedReason = 'Mission 已完成，请先重新开启（重置为草稿）'
const analyzeLockedReason = computed(() => {
  const s = mission.value?.status
  if (s === 'running' || s === 'waiting_approval') return busyReason
  if (s === 'completed') return completedReason
  return ''
})
const dispatchLockedReason = computed(() => analyzeLockedReason.value)

const statusMap = {
  draft: { label: '草稿', type: 'info' },
  running: { label: '执行中', type: 'primary' },
  waiting_approval: { label: '待人工审批', type: 'warning' },
  blocked: { label: '已阻塞', type: 'danger' },
  completed: { label: '已完成', type: 'success' },
  failed: { label: '失败', type: 'danger' },
  canceled: { label: '已取消', type: 'info' }
}
const statusLabel = (s) => statusMap[s]?.label || s
const statusType = (s) => statusMap[s]?.type || 'info'
const taskStatusType = (s) => ({ pending: 'warning', running: 'primary', success: 'success', partial: 'warning', failed: 'danger' }[s] || 'info')
const nodeTypeLabel = (t) => ({ single_agent: '单 Agent', human_gate: '人工门禁', parallel_work_items: '分仓并行开发' }[t] || t)
const nodeRunStatusLabel = (s) => ({ pending: '待执行', running: '运行中', waiting_approval: '待审批', succeeded: '已完成', failed: '失败', rejected: '已打回', canceled: '已归档' }[s] || s)
const nodeRunTagType = (s) => ({ pending: 'info', running: 'primary', waiting_approval: 'warning', succeeded: 'success', failed: 'danger', rejected: 'danger', canceled: 'info' }[s] || 'info')
const nodeRunTimelineType = (s) => ({ running: 'primary', waiting_approval: 'warning', succeeded: 'success', failed: 'danger', rejected: 'danger', canceled: 'info' }[s] || 'info')
const workItemStatusLabel = (s) => ({ pending: '待派发', running: '开发中', pr_opened: '已提 PR', merged: '已合并', failed: '失败', canceled: '已归档' }[s] || s)
const workItemStatusType = (s) => ({ pending: 'info', running: 'primary', pr_opened: 'success', merged: 'success', failed: 'danger', canceled: 'info' }[s] || 'info')
const consolidationTagType = (s) => ({ pending_review: 'warning', applied: 'success', rejected: 'info', failed: 'danger' }[s] || 'info')

const formatDate = (d) => (d ? new Date(d).toLocaleString('zh-CN') : '')

const agentNameById = (id) => {
  const found = agents.value.find(a => a.id === id)
  return found ? found.name : `Agent #${id}`
}

const parseProposalCount = (raw) => {
  try {
    const arr = typeof raw === 'string' ? JSON.parse(raw || '[]') : (raw || [])
    return Array.isArray(arr) ? arr.length : 0
  } catch {
    return 0
  }
}

const loadDetail = async () => {
  try {
    const res = await api.get(`/missions/${route.params.id}`)
    mission.value = res.mission
    project.value = res.project
    repos.value = res.repos || []
    documents.value = res.documents || []
    tasks.value = res.tasks || []
    nodeRuns.value = res.node_runs || []
    workItems.value = res.work_items || []
    consolidations.value = res.consolidations || []
    if (!activeDocKey.value && documents.value.length > 0) {
      activeDocKey.value = documents.value[0].doc_key
    }
  } catch (e) {
    ElMessage.error(e.message || '加载 Mission 详情失败')
  }
}

const startTeamPipeline = async () => {
  starting.value = true
  try {
    await api.post(`/missions/${mission.value.id}/start`, {})
    ElMessage.success('研发流已启动并固化 Team 快照')
    await loadDetail()
  } catch (e) {
    ElMessage.error(e.message || '启动研发流失败')
  } finally {
    starting.value = false
  }
}

const submitStartAnalyze = async () => {
  if (!mission.value.team_id && !analyzeForm.value.agent_id) {
    ElMessage.warning('请选择负责分析的 Agent')
    return
  }
  starting.value = true
  try {
    await api.post(`/missions/${mission.value.id}/start`, {
      agent_id: analyzeForm.value.agent_id || 0,
      extra_prompt: analyzeForm.value.extra_prompt
    })
    ElMessage.success('任务已入队执行，请稍后刷新查看进展')
    showAnalyzeDialog.value = false
    await loadDetail()
  } catch (e) {
    ElMessage.error(e.message || '启动失败')
  } finally {
    starting.value = false
  }
}

const resetMission = async () => {
  try {
    await ElMessageBox.confirm(
      '将把 Mission 重置为草稿，并归档当前节点执行记录与分仓任务。确认后才可以再次启动。',
      '重新开启',
      { type: 'warning', confirmButtonText: '重置为草稿', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  resetting.value = true
  try {
    await api.post(`/missions/${mission.value.id}/reset`, {})
    ElMessage.success('已重置为草稿，可以重新启动')
    await loadDetail()
  } catch (e) {
    ElMessage.error(e.message || '重置失败')
  } finally {
    resetting.value = false
  }
}

const approveMission = async () => {
  approving.value = true
  try {
    await api.post(`/missions/${mission.value.id}/approve`, {})
    ElMessage.success(hasPipeline.value ? '审批已放行，研发流已自动推进至下一节点' : '已审批通过并标记完成')
    await loadDetail()
  } catch (e) {
    ElMessage.error(e.message || '审批失败')
  } finally {
    approving.value = false
  }
}

const openDispatchWorkItems = () => {
  const defaultCoder = agents.value.find(a => a.role === 'coder')?.id || agents.value[0]?.id || null
  if (repos.value.length > 0) {
    dispatchDrafts.value = repos.value.map(r => ({
      repo: r.repo_full_name,
      vcs_provider_id: r.vcs_provider_id || 0,
      agent_id: defaultCoder,
      intent: `实现 Mission #${mission.value.id}（${mission.value.title}）在 ${r.repo_full_name} 的改动`
    }))
  } else {
    dispatchDrafts.value = [{ repo: '', vcs_provider_id: 0, agent_id: defaultCoder, intent: '' }]
  }
  showDispatchDialog.value = true
}

const addWorkItemDraft = () => {
  const defaultCoder = agents.value.find(a => a.role === 'coder')?.id || agents.value[0]?.id || null
  dispatchDrafts.value.push({ repo: '', vcs_provider_id: 0, agent_id: defaultCoder, intent: '' })
}

const submitDispatchWorkItems = async () => {
  const valid = dispatchDrafts.value.filter(d => d.repo && d.repo.trim())
  if (valid.length === 0) {
    ElMessage.warning('请至少填写一个目标仓库')
    return
  }
  dispatching.value = true
  try {
    await api.post(`/missions/${mission.value.id}/work-items/dispatch`, { work_items: valid })
    ElMessage.success(`已派发 ${valid.length} 个分仓研发任务`)
    showDispatchDialog.value = false
    await loadDetail()
  } catch (e) {
    ElMessage.error(e.message || '派发失败')
  } finally {
    dispatching.value = false
  }
}

const triggerConsolidation = async () => {
  consolidating.value = true
  try {
    await api.post(`/missions/${mission.value.id}/consolidate`, {})
    ElMessage.success('已生成项目记忆整理提案，可在项目管理的「待审记忆变更」中审核入库')
    await loadDetail()
  } catch (e) {
    ElMessage.error(e.message || '触发记忆整理失败')
  } finally {
    consolidating.value = false
  }
}

const openNewDoc = () => {
  docForm.value = { doc_key: 'prd', doc_type: 'prd', title: '', content_md: '' }
  showDocDialog.value = true
}

const editDoc = (doc) => {
  docForm.value = { doc_key: doc.doc_key, doc_type: doc.doc_type, title: doc.title, content_md: doc.content_md }
  showDocDialog.value = true
}

const submitDoc = async () => {
  try {
    await api.post(`/missions/${mission.value.id}/documents`, docForm.value)
    ElMessage.success('文档已保存')
    showDocDialog.value = false
    activeDocKey.value = docForm.value.doc_key
    await loadDetail()
  } catch (e) {
    ElMessage.error(e.message || '保存文档失败')
  }
}

const viewDocVersions = async (docKey) => {
  verDocKey.value = docKey
  try {
    docVersions.value = (await api.get(`/missions/${mission.value.id}/documents/versions?doc_key=${encodeURIComponent(docKey)}`)) || []
    showVerDialog.value = true
  } catch (e) {
    ElMessage.error(e.message || '加载历史版本失败')
  }
}

onMounted(async () => {
  await loadDetail()
  try {
    agents.value = (await api.get('/agents')) || []
    const defaultAgent = agents.value.find(a => a.role === 'analyze') || agents.value[0]
    if (defaultAgent) analyzeForm.value.agent_id = defaultAgent.id
  } catch {
    // non-fatal
  }
})
</script>

<style scoped>
.mb-16 { margin-bottom: 16px; }
.mb-12 { margin-bottom: 12px; }
.mt-8 { margin-top: 8px; }
.mr-4 { margin-right: 4px; }
.detail-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  flex-wrap: wrap;
}
.title-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.mission-h2 {
  margin: 0;
  font-size: 18px;
}
.meta-row {
  margin-top: 8px;
  font-size: 13px;
  color: #606266;
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
}
.actions-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.action-tip {
  display: inline-flex;
}
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}
.node-timeline {
  padding-left: 6px;
}
.node-run-title {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.node-run-summary {
  margin-top: 4px;
  font-size: 13px;
  color: #606266;
}
.pr-link {
  color: #409eff;
  text-decoration: none;
  font-weight: 600;
}
.pr-link:hover {
  text-decoration: underline;
}
.doc-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 10px;
}
.doc-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: #606266;
}
.doc-body {
  margin: 0;
  padding: 12px;
  background: #f5f7fa;
  border-radius: 6px;
  white-space: pre-wrap;
  font-size: 13px;
  line-height: 1.6;
}
.task-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.task-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.task-sub {
  margin-top: 6px;
  font-size: 12px;
  color: #909399;
}
.consolidation-mini {
  padding: 8px 10px;
  border: 1px solid #ebeef5;
  border-radius: 6px;
  background: #fafafa;
}
.text-muted {
  color: #909399;
  font-size: 12px;
}
</style>
