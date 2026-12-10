<template>
  <div class="dashboard">
    <el-alert
      v-if="diskWarning"
      :title="diskWarning"
      type="error"
      :closable="false"
      show-icon
      class="disk-warning"
    />

    <!-- 新用户引导 -->
    <el-card v-if="agents.length === 0 || setupStore.setupRequired" class="welcome-card" shadow="hover">
      <div class="welcome-content">
        <h2>欢迎使用 Matea 工作台</h2>
        <p class="welcome-desc">配置好 LLM / VCS 与 Agent 后，即可在下方创建跨仓或通用 Mission</p>
        <el-steps :active="welcomeStep" direction="vertical" class="welcome-steps">
          <el-step title="完成系统配置" description="填写 LLM Provider 与 Gitea/VCS 连接信息">
            <template #extra>
              <el-button size="small" type="primary" @click="router.push('/config')">去配置</el-button>
            </template>
          </el-step>
          <el-step title="创建第一个 Agent" description="创建架构师/分析/研发或通用自定义 Agent">
            <template #extra>
              <el-button size="small" type="primary" @click="router.push('/agents')">去创建</el-button>
            </template>
          </el-step>
          <el-step title="创建 Project 与 Mission" description="配置多仓项目与共享记忆，在 Dash 发起并监测任务">
            <template #extra>
              <el-button size="small" type="primary" @click="router.push('/projects')">去配置项目</el-button>
            </template>
          </el-step>
        </el-steps>
      </div>
    </el-card>

    <!-- 顶部轻量状态条 -->
    <el-row :gutter="16" class="stat-strip">
      <el-col :span="6">
        <el-card shadow="hover">
          <div class="mini-stat">
            <span class="mini-label">进行中 Mission</span>
            <span class="mini-value primary">{{ runningMissionCount }}</span>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card shadow="hover">
          <div class="mini-stat">
            <span class="mini-label">待人工审批</span>
            <span class="mini-value warning">{{ waitingApprovalCount }}</span>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card shadow="hover">
          <div class="mini-stat">
            <span class="mini-label">异常阻塞</span>
            <span class="mini-value danger">{{ blockedMissionCount }}</span>
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card shadow="hover">
          <div class="mini-stat">
            <span class="mini-label">活跃 Agent / 项目</span>
            <span class="mini-value">{{ stats.total_agents || 0 }} / {{ projects.length }}</span>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <!-- Mission 监控卡片面板 -->
    <el-card class="mt-20">
      <template #header>
        <div class="card-header">
          <div class="header-title">
            <span>Mission 监控看板</span>
            <el-select v-model="filterProjectId" placeholder="全部项目" clearable size="small" style="width: 180px" @change="loadMissions">
              <el-option v-for="p in projects" :key="p.id" :label="p.name" :value="p.id" />
            </el-select>
            <el-select v-model="filterStatus" placeholder="全部状态" clearable size="small" style="width: 140px" @change="loadMissions">
              <el-option v-for="(meta, key) in missionStatusMeta" :key="key" :label="meta.label" :value="key" />
            </el-select>
          </div>
          <div class="header-actions">
            <el-button size="small" @click="loadMissions">刷新</el-button>
            <el-button size="small" @click="router.push('/projects')">项目管理</el-button>
            <el-button size="small" type="primary" @click="openCreateMission">新建 Mission</el-button>
          </div>
        </div>
      </template>

      <div v-if="missions.length === 0" class="empty-missions">
        <el-empty description="暂无 Mission，先创建一个跨仓或通用任务开始协作">
          <el-button type="primary" @click="openCreateMission">新建 Mission</el-button>
        </el-empty>
      </div>

      <el-row v-else :gutter="16">
        <el-col v-for="m in missions" :key="m.id" :xs="24" :sm="12" :lg="8" class="mission-col">
          <el-card shadow="hover" class="mission-card" @click="router.push(`/missions/${m.id}`)">
            <div class="mission-card-top">
              <span class="mission-id">#{{ m.id }}</span>
              <el-tag :type="statusMeta(m.status).type" size="small" effect="dark">
                {{ statusMeta(m.status).label }}
              </el-tag>
            </div>
            <h3 class="mission-title">{{ m.title }}</h3>
            <div class="mission-meta">
              <el-tag size="small" type="info">{{ m.project_name || `Project #${m.project_id}` }}</el-tag>
              <el-tag v-if="m.team_name" size="small" type="success" effect="plain">Team: {{ m.team_name }}</el-tag>
              <el-tag v-if="m.current_node_key" size="small" effect="plain">阶段: {{ m.current_node_key }}</el-tag>
              <el-tag v-if="m.difficulty" size="small" type="warning" effect="plain">难度 {{ m.difficulty }}</el-tag>
            </div>
            <div class="mission-footer">
              <span>{{ m.repo_count || 0 }} 仓 · {{ m.doc_count || 0 }} 文档<span v-if="m.work_item_count"> · {{ m.work_item_count }} 分仓项</span></span>
              <span class="mission-time">{{ formatDate(m.updated_at) }}</span>
            </div>
          </el-card>
        </el-col>
      </el-row>
    </el-card>

    <!-- 最近单仓任务与健康状态 -->
    <el-row :gutter="20" class="mt-20">
      <el-col :span="14">
        <el-card>
          <template #header>
            <div class="card-header">
              <span>最近执行任务</span>
              <el-button type="primary" link @click="router.push('/tasks')">查看全部 →</el-button>
            </div>
          </template>
          <el-table :data="recentTasks" size="small" style="width: 100%">
            <el-table-column prop="id" label="ID" width="60" />
            <el-table-column prop="task_type" label="类型" width="130">
              <template #default="{ row }">
                <el-tag size="small" type="info">{{ row.task_type }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="目标">
              <template #default="{ row }">
                <span v-if="row.mission_id">Mission #{{ row.mission_id }}</span>
                <span v-else>{{ row.repo || '-' }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="status" label="状态" width="90">
              <template #default="{ row }">
                <el-tag :type="getTaskStatusType(row.status)" size="small">{{ taskStatusLabels[row.status] || row.status }}</el-tag>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-col>
      <el-col :span="10" v-if="healthSummary">
        <el-card shadow="hover">
          <HealthStatus :summary="healthSummary" />
        </el-card>
      </el-col>
    </el-row>

    <!-- 新建 Mission 弹窗 -->
    <el-dialog v-model="showCreateDialog" title="新建 Mission" width="640px">
      <el-form :model="newMission" label-width="100px">
        <el-form-item label="Mission 标题" required>
          <el-input v-model="newMission.title" placeholder="例如：用户中心 OIDC 登录改版（前后端联调）" />
        </el-form-item>
        <el-form-item label="所属 Project" required>
          <el-select v-model="newMission.project_id" placeholder="选择项目（可先在项目管理中创建）" style="width: 100%" @change="loadTeamsForProject">
            <el-option v-for="p in projects" :key="p.id" :label="`${p.name} (${p.repos?.length || 0} 仓)`" :value="p.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="关联 Team">
          <el-select v-model="newMission.team_id" clearable placeholder="自由模式（不绑定 Team）" style="width: 100%">
            <el-option
              v-for="pt in projectTeams"
              :key="pt.team_id"
              :label="`${pt.team?.name || `Team #${pt.team_id}`}${pt.is_default ? '（默认）' : ''}`"
              :value="pt.team_id"
            />
          </el-select>
          <div class="form-hint" v-if="projectTeams.length === 0">
            该项目尚未绑定 Team（可留空走 P0 自由模式，或前往项目管理绑定研发流）
          </div>
        </el-form-item>
        <el-form-item label="预估难度">
          <el-radio-group v-model="newMission.difficulty">
            <el-radio-button value="">自动/未定</el-radio-button>
            <el-radio-button value="S">S</el-radio-button>
            <el-radio-button value="M">M</el-radio-button>
            <el-radio-button value="L">L</el-radio-button>
            <el-radio-button value="XL">XL</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="初始需求文档">
          <el-input
            v-model="newMission.prd_content"
            type="textarea"
            :rows="7"
            placeholder="粘贴 PRD / 需求背景 / 验收标准（Markdown），也可留空后由架构师起草"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showCreateDialog = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="submitCreateMission">创建并进入</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import api, { getHealthSummary } from '../api'
import { useSetupStore } from '../stores/setup'
import HealthStatus from './HealthStatus.vue'

const router = useRouter()
const setupStore = useSetupStore()

const stats = ref({})
const agents = ref([])
const recentTasks = ref([])
const projects = ref([])
const missions = ref([])
const healthSummary = ref(null)

const filterProjectId = ref(null)
const filterStatus = ref('')
const showCreateDialog = ref(false)
const creating = ref(false)
const projectTeams = ref([])
const newMission = ref({
  title: '',
  project_id: null,
  team_id: null,
  difficulty: '',
  prd_content: ''
})

const missionStatusMeta = {
  draft: { label: '草稿', type: 'info' },
  running: { label: '执行中', type: 'primary' },
  waiting_approval: { label: '待人工审批', type: 'warning' },
  blocked: { label: '已阻塞', type: 'danger' },
  completed: { label: '已完成', type: 'success' },
  failed: { label: '失败', type: 'danger' },
  canceled: { label: '已取消', type: 'info' }
}

const statusMeta = (s) => missionStatusMeta[s] || { label: s || '未知', type: 'info' }

const runningMissionCount = computed(() => missions.value.filter(m => m.status === 'running').length)
const waitingApprovalCount = computed(() => missions.value.filter(m => m.status === 'waiting_approval').length)
const blockedMissionCount = computed(() => missions.value.filter(m => m.status === 'blocked' || m.status === 'failed').length)

const welcomeStep = computed(() => {
  if (setupStore.setupRequired) return 0
  if (agents.value.length === 0) return 1
  if (projects.value.length === 0) return 2
  return 3
})

const diskWarning = computed(() => {
  const d = healthSummary.value?.components?.disk
  return d && d.status === 'degraded' ? d.message : ''
})

const taskStatusLabels = { pending: '待处理', running: '运行中', success: '成功', partial: '部分完成', failed: '失败' }
const getTaskStatusType = (status) => ({ pending: 'warning', running: 'info', success: 'success', partial: 'warning', failed: 'danger' }[status] || 'info')

const formatDate = (dateStr) => {
  if (!dateStr) return '-'
  return new Date(dateStr).toLocaleString('zh-CN')
}

const loadMissions = async () => {
  try {
    const params = new URLSearchParams()
    if (filterProjectId.value) params.set('project_id', filterProjectId.value)
    if (filterStatus.value) params.set('status', filterStatus.value)
    const q = params.toString() ? `?${params.toString()}` : ''
    missions.value = (await api.get(`/missions${q}`)) || []
  } catch (e) {
    ElMessage.error(e.message || '加载 Mission 列表失败')
  }
}

const loadTeamsForProject = async (projectId) => {
  projectTeams.value = []
  newMission.value.team_id = null
  if (!projectId) return
  try {
    const list = (await api.get(`/projects/${projectId}/teams`)) || []
    projectTeams.value = list
    const def = list.find(item => item.is_default)
    if (def) {
      newMission.value.team_id = def.team_id
    }
  } catch {
    projectTeams.value = []
  }
}

const openCreateMission = async () => {
  if (projects.value.length === 0) {
    ElMessage.warning('请先在「项目管理」中创建一个 Project')
    router.push('/projects')
    return
  }
  const firstProjId = projects.value[0]?.id || null
  newMission.value = {
    title: '',
    project_id: firstProjId,
    team_id: null,
    difficulty: '',
    prd_content: ''
  }
  showCreateDialog.value = true
  await loadTeamsForProject(firstProjId)
}

const submitCreateMission = async () => {
  if (!newMission.value.title.trim() || !newMission.value.project_id) {
    ElMessage.warning('请填写 Mission 标题并选择 Project')
    return
  }
  creating.value = true
  try {
    const payload = {
      ...newMission.value,
      team_id: newMission.value.team_id ? Number(newMission.value.team_id) : 0
    }
    const created = await api.post('/missions', payload)
    ElMessage.success('Mission 已创建')
    showCreateDialog.value = false
    router.push(`/missions/${created.id}`)
  } catch (e) {
    ElMessage.error(e.message || '创建失败')
  } finally {
    creating.value = false
  }
}

onMounted(async () => {
  try {
    const [statsData, agentsData, tasksData, projectsData] = await Promise.all([
      api.get('/stats'),
      api.get('/agents'),
      api.get('/tasks?limit=8'),
      api.get('/projects')
    ])
    stats.value = statsData || {}
    agents.value = agentsData || []
    recentTasks.value = tasksData?.data || []
    projects.value = projectsData || []
  } catch (error) {
    console.error('Failed to load dashboard data:', error)
  }
  loadMissions()
  try {
    healthSummary.value = await getHealthSummary()
  } catch {
    // non-fatal
  }
})
</script>

<style scoped>
.dashboard {
  padding: 10px;
}
.welcome-card {
  margin-bottom: 16px;
  background: linear-gradient(135deg, #e8f4fd 0%, #f0f9ff 100%);
}
.welcome-content {
  padding: 6px 12px;
}
.welcome-content h2 {
  margin: 0 0 6px 0;
}
.welcome-desc {
  color: #606266;
  margin-bottom: 14px;
}
.welcome-steps {
  max-width: 560px;
}
.mini-stat {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.mini-label {
  color: #606266;
  font-size: 13px;
}
.mini-value {
  font-size: 26px;
  font-weight: 700;
  color: #303133;
}
.mini-value.primary { color: #409eff; }
.mini-value.warning { color: #e6a23c; }
.mini-value.danger { color: #f56c6c; }
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}
.header-title,
.header-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}
.mission-col {
  margin-bottom: 16px;
}
.mission-card {
  cursor: pointer;
  transition: transform 0.15s ease;
}
.mission-card:hover {
  transform: translateY(-2px);
}
.mission-card-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
}
.mission-id {
  font-family: monospace;
  color: #909399;
  font-size: 12px;
}
.mission-title {
  margin: 0 0 10px 0;
  font-size: 15px;
  line-height: 1.4;
  color: #303133;
}
.mission-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 12px;
}
.mission-footer {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
  color: #909399;
  border-top: 1px solid #f0f2f5;
  padding-top: 8px;
}
.mt-20 {
  margin-top: 16px;
}
.disk-warning {
  margin-bottom: 16px;
}
.form-hint {
  font-size: 12px;
  color: #909399;
  line-height: 1.4;
  margin-top: 4px;
}
</style>
