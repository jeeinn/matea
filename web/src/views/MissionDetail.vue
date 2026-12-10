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
          <el-button size="small" type="primary" @click="showAnalyzeDialog = true">发起跨仓分析</el-button>
          <el-button
            v-if="mission.status === 'waiting_approval'"
            size="small"
            type="success"
            @click="approveMission"
          >
            审批通过并完成
          </el-button>
        </div>
      </div>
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

      <!-- 右侧：执行任务记录 -->
      <el-col :span="9">
        <el-card>
          <template #header>
            <div class="card-header">
              <span>执行任务记录</span>
              <span class="text-muted">共 {{ tasks.length }} 条</span>
            </div>
          </template>
          <el-empty v-if="tasks.length === 0" description="尚未触发 Agent 执行" />
          <div v-else class="task-list">
            <el-card v-for="t in tasks" :key="t.id" shadow="never" class="task-card">
              <div class="task-head">
                <strong>Task #{{ t.id }} ({{ t.task_type }})</strong>
                <el-tag size="small" :type="taskStatusType(t.status)">{{ t.status }}</el-tag>
              </div>
              <div class="task-sub">写回通道：<code>{{ t.output_sink || 'vcs' }}</code></div>
              <el-alert v-if="t.error" :title="t.error" type="error" :closable="false" class="mt-8" />
            </el-card>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <!-- 发起跨仓分析弹窗 -->
    <el-dialog v-model="showAnalyzeDialog" title="发起跨仓只读分析" width="520px">
      <el-form :model="analyzeForm" label-width="100px">
        <el-form-item label="选择 Agent" required>
          <el-select v-model="analyzeForm.agent_id" placeholder="选择负责分析的 Agent" style="width: 100%">
            <el-option v-for="a in agents" :key="a.id" :label="`${a.name} (${a.role} / ${a.model})`" :value="a.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="附加要求">
          <el-input v-model="analyzeForm.extra_prompt" type="textarea" :rows="4" placeholder="例如：重点核查前后端登录态接口字段对齐与回归测试清单" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showAnalyzeDialog = false">取消</el-button>
        <el-button type="primary" :loading="starting" @click="submitStartAnalyze">启动分析</el-button>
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
import { ref, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import api from '../api'

const route = useRoute()
const router = useRouter()

const mission = ref(null)
const project = ref(null)
const repos = ref([])
const documents = ref([])
const tasks = ref([])
const agents = ref([])
const activeDocKey = ref('')

const showAnalyzeDialog = ref(false)
const starting = ref(false)
const analyzeForm = ref({ agent_id: null, extra_prompt: '' })

const showDocDialog = ref(false)
const docForm = ref({ doc_key: 'prd', doc_type: 'prd', title: '', content_md: '' })
const showVerDialog = ref(false)
const verDocKey = ref('')
const docVersions = ref([])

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

const loadDetail = async () => {
  try {
    const res = await api.get(`/missions/${route.params.id}`)
    mission.value = res.mission
    project.value = res.project
    repos.value = res.repos || []
    documents.value = res.documents || []
    tasks.value = res.tasks || []
    if (!activeDocKey.value && documents.value.length > 0) {
      activeDocKey.value = documents.value[0].doc_key
    }
  } catch (e) {
    ElMessage.error(e.message || '加载 Mission 详情失败')
  }
}

const submitStartAnalyze = async () => {
  if (!analyzeForm.value.agent_id) {
    ElMessage.warning('请选择负责分析的 Agent')
    return
  }
  starting.value = true
  try {
    await api.post(`/missions/${mission.value.id}/start`, analyzeForm.value)
    ElMessage.success('跨仓分析任务已入队执行，请稍后刷新查看产出文档')
    showAnalyzeDialog.value = false
    await loadDetail()
  } catch (e) {
    ElMessage.error(e.message || '启动失败')
  } finally {
    starting.value = false
  }
}

const approveMission = async () => {
  try {
    await api.post(`/missions/${mission.value.id}/approve`, { status: 'completed', current_node_key: 'done' })
    ElMessage.success('已审批通过并标记完成')
    await loadDetail()
  } catch (e) {
    ElMessage.error(e.message || '审批失败')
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
  gap: 8px;
}
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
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
.text-muted {
  color: #909399;
  font-size: 12px;
}
</style>
