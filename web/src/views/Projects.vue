<template>
  <div class="projects-page">
    <el-row :gutter="16">
      <!-- 左侧：Project 列表与 VCS 提供方入口 -->
      <el-col :span="8">
        <el-card>
          <template #header>
            <div class="card-header">
              <span>项目列表（Projects）</span>
              <div class="btn-group">
                <el-button size="small" @click="showVCSDialog = true">VCS 提供方</el-button>
                <el-button size="small" type="primary" @click="showCreateProj = true">新建项目</el-button>
              </div>
            </div>
          </template>

          <el-empty v-if="projects.length === 0" description="暂无项目" />
          <div v-else class="project-list">
            <div
              v-for="p in projects"
              :key="p.id"
              :class="['project-item', { active: selectedProject?.id === p.id }]"
              @click="selectProject(p)"
            >
              <div class="proj-head">
                <strong>{{ p.name }}</strong>
                <el-tag size="small" :type="p.kind === 'general' ? 'success' : 'primary'">
                  {{ p.kind === 'general' ? '通用知识' : '软件研发' }}
                </el-tag>
              </div>
              <div class="proj-sub">
                <code>{{ p.slug }}</code> · {{ p.repos?.length || 0 }} 个仓库
              </div>
            </div>
          </div>
        </el-card>
      </el-col>

      <!-- 右侧：选中项目详情（多仓绑定 + 共享记忆 Wiki） -->
      <el-col :span="16">
        <el-card v-if="!selectedProject">
          <el-empty description="请选择左侧项目查看多仓配置与共享记忆 Wiki" />
        </el-card>

        <el-card v-else>
          <template #header>
            <div class="card-header">
              <div>
                <strong>{{ selectedProject.name }}</strong>
                <span class="sub-slug">({{ selectedProject.slug }})</span>
              </div>
              <el-button size="small" type="danger" plain @click="deleteCurrentProject">删除项目</el-button>
            </div>
          </template>

          <el-tabs v-model="activeTab">
            <!-- Tab 1: 关联代码仓库 -->
            <el-tab-pane label="关联代码仓库" name="repos">
              <div class="toolbar">
                <span class="hint">软件研发项目可绑定多个跨平台仓库；通用知识项目可保持 0 个仓库。</span>
                <div>
                  <el-button size="small" @click="addRepoRow">添加仓库</el-button>
                  <el-button size="small" type="primary" :loading="savingRepos" @click="saveRepos">保存仓库配置</el-button>
                </div>
              </div>

              <el-table :data="editableRepos" size="small" style="width: 100%">
                <el-table-column label="VCS 提供方" width="160">
                  <template #default="{ row }">
                    <el-select v-model="row.vcs_provider_id" size="small" placeholder="选择提供方">
                      <el-option v-for="vp in vcsProviders" :key="vp.id" :label="`${vp.name} (${vp.driver})`" :value="vp.id" />
                    </el-select>
                  </template>
                </el-table-column>
                <el-table-column label="仓库（owner/repo）">
                  <template #default="{ row }">
                    <el-input v-model="row.repo_full_name" size="small" placeholder="acme/be-api" />
                  </template>
                </el-table-column>
                <el-table-column label="角色标签" width="120">
                  <template #default="{ row }">
                    <el-input v-model="row.role_tag" size="small" placeholder="backend / frontend" />
                  </template>
                </el-table-column>
                <el-table-column label="主仓" width="60" align="center">
                  <template #default="{ row }">
                    <el-checkbox v-model="row.is_primary" />
                  </template>
                </el-table-column>
                <el-table-column label="操作" width="70">
                  <template #default="{ $index }">
                    <el-button size="small" type="danger" link @click="editableRepos.splice($index, 1)">移除</el-button>
                  </template>
                </el-table-column>
              </el-table>
            </el-tab-pane>

            <!-- Tab 2: 共享记忆 Wiki -->
            <el-tab-pane label="共享记忆 Wiki (L3)" name="memory">
              <div class="toolbar">
                <div class="mem-filters">
                  <el-input
                    v-model="memSearchQuery"
                    size="small"
                    placeholder="FTS5 检索记忆（支持中文/英文）"
                    clearable
                    style="width: 240px"
                    @keyup.enter="loadMemories"
                    @clear="loadMemories"
                  />
                  <el-select v-model="memTierFilter" size="small" placeholder="全部分区" clearable style="width: 130px" @change="loadMemories">
                    <el-option label="core (架构事实)" value="core" />
                    <el-option label="procedural (测试/流程)" value="procedural" />
                    <el-option label="episodic (需求变更)" value="episodic" />
                    <el-option label="artifacts (产物索引)" value="artifacts" />
                  </el-select>
                  <el-checkbox v-model="memIncludeStale" size="small" @change="loadMemories">含已降权(stale)</el-checkbox>
                  <el-button size="small" @click="loadMemories">搜索</el-button>
                </div>
                <el-button size="small" type="primary" @click="openNewMemory">新增 / 更新记忆</el-button>
              </div>

              <el-empty v-if="memories.length === 0" description="暂无共享记忆，可手动沉淀项目架构、构建命令、测试流程或需求变更" />
              <div v-else class="memory-list">
                <el-card v-for="m in memories" :key="m.id" shadow="never" class="memory-item">
                  <div class="mem-header">
                    <div class="mem-title-line">
                      <el-tag size="small" :type="tierTagType(m.tier)">{{ m.tier }}</el-tag>
                      <strong>{{ m.title }}</strong>
                      <code>{{ m.page_key }}</code>
                      <el-tag size="small" effect="plain">v{{ m.version }}</el-tag>
                      <el-tag v-if="m.pinned" size="small" type="warning">已置顶</el-tag>
                      <el-tag v-if="m.status === 'stale'" size="small" type="info">已降权</el-tag>
                      <span class="conf-text">置信度 {{ (m.confidence || 0).toFixed(2) }}</span>
                    </div>
                    <div class="mem-actions">
                      <el-button size="small" link type="primary" @click="editMemory(m)">编辑新版本</el-button>
                      <el-button size="small" link type="success" @click="confirmMemory(m)">确认过目</el-button>
                      <el-button size="small" link type="warning" @click="toggleStale(m)">
                        {{ m.status === 'stale' ? '恢复活跃' : '标记过期' }}
                      </el-button>
                      <el-button size="small" link @click="openHistory(m.page_key)">历史</el-button>
                    </div>
                  </div>
                  <p v-if="m.summary" class="mem-summary">{{ m.summary }}</p>
                  <pre class="mem-content">{{ m.content_md }}</pre>
                </el-card>
              </div>
            </el-tab-pane>

            <!-- Tab 3: 关联 Team 绑定（P1 多对多 + 默认 Team + 席位/仓库映射） -->
            <el-tab-pane label="关联 Team 绑定" name="teams">
              <div class="toolbar">
                <span class="hint">为项目绑定多个 Team 模板并设置默认流程；可配置仓库 → Agent 映射供分仓开发自动派发。</span>
                <div class="btn-group">
                  <el-button size="small" @click="addTeamBindingRow" :disabled="allTeams.length === 0">绑定 Team</el-button>
                  <el-button size="small" type="primary" :loading="savingTeams" @click="saveProjectTeams">保存 Team 绑定</el-button>
                </div>
              </div>

              <el-empty v-if="allTeams.length === 0" description="暂无可用 Team 模板，请先在「团队与流程」页创建">
                <el-button type="primary" size="small" @click="$router.push('/teams')">前往创建 Team</el-button>
              </el-empty>
              <el-empty v-else-if="editableTeamBindings.length === 0" description="尚未为该项目绑定 Team（新建 Mission 时将走 P0 自由模式）" />
              <div v-else class="binding-list">
                <el-card v-for="(tb, idx) in editableTeamBindings" :key="idx" shadow="never" class="binding-card">
                  <div class="binding-head">
                    <div class="binding-left">
                      <el-select v-model="tb.team_id" size="small" placeholder="选择 Team 模板" style="width: 220px">
                        <el-option v-for="t in allTeams" :key="t.id" :label="`${t.name} (${t.category})`" :value="t.id" />
                      </el-select>
                      <el-checkbox v-model="tb.is_default" size="small" @change="(val) => onDefaultTeamChange(idx, val)">
                        设为项目默认 Team
                      </el-checkbox>
                    </div>
                    <el-button size="small" type="danger" link @click="editableTeamBindings.splice(idx, 1)">解除绑定</el-button>
                  </div>

                  <div class="repo-map-section">
                    <div class="repo-map-header">
                      <span class="hint">仓库 / 席位 → Agent 映射（repo_bindings）</span>
                      <el-button size="small" link type="primary" @click="addRepoMappingRow(tb)">+ 添加映射</el-button>
                    </div>
                    <div v-for="(pair, pIdx) in tb.mappingRows" :key="pIdx" class="mapping-row">
                      <el-select v-model="pair.repo" size="small" filterable allow-create default-first-option placeholder="目标仓库或角色" style="width: 220px">
                        <el-option v-for="r in editableRepos" :key="r.repo_full_name" :label="r.repo_full_name" :value="r.repo_full_name" />
                      </el-select>
                      <span class="arrow-sep">→</span>
                      <el-select v-model="pair.agent" size="small" filterable allow-create default-first-option placeholder="执行 Agent 名称或 ID" style="width: 200px">
                        <el-option v-for="a in allAgents" :key="a.id" :label="`${a.name} (${a.role})`" :value="a.name" />
                      </el-select>
                      <el-button size="small" link type="danger" @click="tb.mappingRows.splice(pIdx, 1)">移除</el-button>
                    </div>
                  </div>
                </el-card>
              </div>
            </el-tab-pane>

            <!-- Tab 4: 待审记忆变更（P1 MemoryConsolidator 提案审核） -->
            <el-tab-pane :label="pendingConsolidationCount > 0 ? `待审记忆变更 (${pendingConsolidationCount})` : '待审记忆变更'" name="consolidations">
              <div class="toolbar">
                <span class="hint">Mission 完成后由 MemoryConsolidator 自动蒸馏的共享记忆提案，人工批准后以 0.90 置信度入库（受 pinned 保护）。</span>
                <el-button size="small" @click="loadConsolidations">刷新提案</el-button>
              </div>

              <el-empty v-if="consolidations.length === 0" description="暂无记忆整理提案记录" />
              <div v-else class="consolidation-list">
                <el-card v-for="run in consolidations" :key="run.id" shadow="never" class="consolidation-card">
                  <div class="mem-header">
                    <div class="mem-title-line">
                      <strong>批次 #{{ run.id }}</strong>
                      <el-tag size="small" effect="plain">Mission #{{ run.mission_id }}</el-tag>
                      <el-tag size="small" :type="consolidationStatusType(run.status)">{{ consolidationStatusLabel(run.status) }}</el-tag>
                      <span class="conf-text">{{ formatDate(run.created_at) }}</span>
                    </div>
                    <div class="mem-actions" v-if="run.status === 'pending_review'">
                      <el-button size="small" type="success" @click="approveConsolidation(run)">批准入库</el-button>
                      <el-button size="small" type="danger" plain @click="rejectConsolidation(run)">驳回</el-button>
                    </div>
                  </div>

                  <div class="proposal-list">
                    <div v-for="(p, pIdx) in parseProposals(run.proposals)" :key="pIdx" class="proposal-item">
                      <div class="mem-title-line">
                        <el-tag size="small" :type="p.op === 'SUPERSEDE' ? 'warning' : 'success'" effect="dark">{{ p.op || 'ADD' }}</el-tag>
                        <el-tag size="small" :type="tierTagType(p.tier)">{{ p.tier }}</el-tag>
                        <strong>{{ p.title }}</strong>
                        <code>{{ p.page_key }}</code>
                      </div>
                      <p v-if="p.summary" class="mem-summary">{{ p.summary }}</p>
                      <p v-if="p.reason" class="hint">理由：{{ p.reason }}</p>
                      <pre class="mem-content">{{ p.content_md }}</pre>
                    </div>
                  </div>
                </el-card>
              </div>
            </el-tab-pane>
          </el-tabs>
        </el-card>
      </el-col>
    </el-row>

    <!-- 新建项目弹窗 -->
    <el-dialog v-model="showCreateProj" title="新建 Project" width="520px">
      <el-form :model="newProj" label-width="90px">
        <el-form-item label="名称" required>
          <el-input v-model="newProj.name" placeholder="例如：商城核心系统" />
        </el-form-item>
        <el-form-item label="Slug" required>
          <el-input v-model="newProj.slug" placeholder="例如：shop-core（全局唯一）" />
        </el-form-item>
        <el-form-item label="类型">
          <el-radio-group v-model="newProj.kind">
            <el-radio value="software">软件研发（多仓）</el-radio>
            <el-radio value="general">通用知识/内容（可无仓）</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="描述">
          <el-input v-model="newProj.description" type="textarea" :rows="3" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showCreateProj = false">取消</el-button>
        <el-button type="primary" @click="submitCreateProj">创建</el-button>
      </template>
    </el-dialog>

    <!-- VCS 提供方管理弹窗 -->
    <el-dialog v-model="showVCSDialog" title="可插拔 VCS 提供方（Gitea / GitHub / Gitee）" width="640px">
      <el-form :model="newVCS" inline class="mb-12">
        <el-form-item label="名称">
          <el-input v-model="newVCS.name" size="small" placeholder="local-gitea" style="width: 120px" />
        </el-form-item>
        <el-form-item label="驱动">
          <el-select v-model="newVCS.driver" size="small" style="width: 100px">
            <el-option label="gitea" value="gitea" />
            <el-option label="github" value="github" />
            <el-option label="gitee" value="gitee" />
            <el-option label="gitlab" value="gitlab" />
          </el-select>
        </el-form-item>
        <el-form-item label="地址">
          <el-input v-model="newVCS.base_url" size="small" placeholder="http://127.0.0.1:3000" style="width: 200px" />
        </el-form-item>
        <el-form-item>
          <el-button size="small" type="primary" @click="submitCreateVCS">添加</el-button>
        </el-form-item>
      </el-form>

      <el-table :data="vcsProviders" size="small" style="width: 100%">
        <el-table-column prop="id" label="ID" width="55" />
        <el-table-column prop="name" label="名称" width="130" />
        <el-table-column prop="driver" label="驱动" width="90" />
        <el-table-column prop="base_url" label="Base URL" />
        <el-table-column label="操作" width="70">
          <template #default="{ row }">
            <el-button size="small" type="danger" link @click="deleteVCS(row.id)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-dialog>

    <!-- 新增/编辑共享记忆弹窗 -->
    <el-dialog v-model="showMemDialog" title="保存项目共享记忆" width="620px">
      <el-form :model="memForm" label-width="100px">
        <el-form-item label="Page Key" required>
          <el-input v-model="memForm.page_key" placeholder="如 arch/auth-oidc、proc/testing" />
        </el-form-item>
        <el-form-item label="认知分区" required>
          <el-select v-model="memForm.tier" style="width: 100%">
            <el-option label="core — 架构与接口契约事实" value="core" />
            <el-option label="procedural — 构建命令与测试流程" value="procedural" />
            <el-option label="episodic — 需求变更与功能新增记录" value="episodic" />
            <el-option label="artifacts — 构建产物与资料索引" value="artifacts" />
          </el-select>
        </el-form-item>
        <el-form-item label="标题" required>
          <el-input v-model="memForm.title" />
        </el-form-item>
        <el-form-item label="L0 极简摘要">
          <el-input v-model="memForm.summary" placeholder="一句话摘要（自动注入 Prompt）" />
        </el-form-item>
        <el-form-item label="检索标签">
          <el-input v-model="memForm.tagsText" placeholder="逗号分隔中英同义检索词，如 auth,jwt,登录态" />
        </el-form-item>
        <el-form-item label="正文 (MD)" required>
          <el-input v-model="memForm.content_md" type="textarea" :rows="6" />
        </el-form-item>
        <el-form-item label="置顶保护">
          <el-checkbox v-model="memForm.pinned">Pinned（防止 Agent 自动覆盖）</el-checkbox>
          <el-checkbox v-model="memForm.allow_override_pinned" style="margin-left: 16px">允许覆盖已有置顶版本</el-checkbox>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showMemDialog = false">取消</el-button>
        <el-button type="primary" @click="submitMemory">保存新版本</el-button>
      </template>
    </el-dialog>

    <!-- 记忆历史替代链弹窗 -->
    <el-dialog v-model="showHistoryDialog" :title="`版本历史：${historyPageKey}`" width="640px">
      <el-timeline>
        <el-timeline-item
          v-for="item in historyItems"
          :key="item.id"
          :timestamp="`v${item.version} · ${item.valid_to ? '已被替代' : '现行有效'}`"
          :type="item.valid_to ? 'info' : 'primary'"
        >
          <strong>{{ item.title }}</strong>（conf={{ (item.confidence || 0).toFixed(2) }}）
          <pre class="mem-content">{{ item.content_md }}</pre>
        </el-timeline-item>
      </el-timeline>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, computed, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '../api'

const projects = ref([])
const vcsProviders = ref([])
const allTeams = ref([])
const allAgents = ref([])
const selectedProject = ref(null)
const activeTab = ref('repos')
const editableRepos = ref([])
const savingRepos = ref(false)
const editableTeamBindings = ref([])
const savingTeams = ref(false)
const consolidations = ref([])

const pendingConsolidationCount = computed(() =>
  consolidations.value.filter(r => r.status === 'pending_review').length
)

const showCreateProj = ref(false)
const newProj = ref({ name: '', slug: '', kind: 'software', description: '' })

const showVCSDialog = ref(false)
const newVCS = ref({ name: '', driver: 'gitea', base_url: '' })

const memories = ref([])
const memSearchQuery = ref('')
const memTierFilter = ref('')
const memIncludeStale = ref(false)
const showMemDialog = ref(false)
const memForm = ref({
  page_key: '', tier: 'core', title: '', summary: '', content_md: '', tagsText: '', pinned: false, allow_override_pinned: true
})
const showHistoryDialog = ref(false)
const historyPageKey = ref('')
const historyItems = ref([])

const tierTagType = (tier) => ({ core: 'primary', procedural: 'success', episodic: 'warning', artifacts: 'info' }[tier] || 'info')
const consolidationStatusType = (s) => ({ pending_review: 'warning', applied: 'success', rejected: 'info', failed: 'danger' }[s] || 'info')
const consolidationStatusLabel = (s) => ({ pending_review: '待审核', applied: '已入库', rejected: '已驳回', failed: '失败' }[s] || s)
const formatDate = (d) => (d ? new Date(d).toLocaleString('zh-CN') : '-')

const parseProposals = (raw) => {
  try {
    const arr = typeof raw === 'string' ? JSON.parse(raw || '[]') : (raw || [])
    return Array.isArray(arr) ? arr : []
  } catch {
    return []
  }
}

const loadAll = async () => {
  const [pList, vpList, tList, aList] = await Promise.all([
    api.get('/projects'),
    api.get('/vcs-providers'),
    api.get('/teams'),
    api.get('/agents')
  ])
  projects.value = pList || []
  vcsProviders.value = vpList || []
  allTeams.value = tList || []
  allAgents.value = aList || []
  if (selectedProject.value) {
    const refreshed = projects.value.find(p => p.id === selectedProject.value.id)
    if (refreshed) selectProject(refreshed)
  } else if (projects.value.length > 0) {
    selectProject(projects.value[0])
  }
}

const selectProject = (p) => {
  selectedProject.value = p
  editableRepos.value = (p.repos || []).map(r => ({ ...r }))
  loadMemories()
  loadProjectTeams()
  loadConsolidations()
}

const loadProjectTeams = async () => {
  if (!selectedProject.value) return
  try {
    const details = (await api.get(`/projects/${selectedProject.value.id}/teams`)) || []
    editableTeamBindings.value = details.map(d => {
      let mapObj = {}
      try {
        mapObj = typeof d.repo_bindings === 'string' ? JSON.parse(d.repo_bindings || '{}') : (d.repo_bindings || {})
      } catch {
        mapObj = {}
      }
      const mappingRows = Object.entries(mapObj).map(([repo, agent]) => ({ repo, agent: String(agent) }))
      return {
        team_id: d.team_id,
        is_default: !!d.is_default,
        mappingRows
      }
    })
  } catch (e) {
    ElMessage.error(e.message || '加载项目 Team 绑定失败')
  }
}

const addTeamBindingRow = () => {
  const used = new Set(editableTeamBindings.value.map(b => b.team_id))
  const candidate = allTeams.value.find(t => !used.has(t.id)) || allTeams.value[0]
  if (!candidate) return
  editableTeamBindings.value.push({
    team_id: candidate.id,
    is_default: editableTeamBindings.value.length === 0,
    mappingRows: []
  })
}

const onDefaultTeamChange = (idx, checked) => {
  if (!checked) return
  editableTeamBindings.value.forEach((b, i) => {
    if (i !== idx) b.is_default = false
  })
}

const addRepoMappingRow = (tb) => {
  tb.mappingRows.push({
    repo: editableRepos.value[0]?.repo_full_name || '',
    agent: allAgents.value.find(a => a.role === 'coder')?.name || allAgents.value[0]?.name || ''
  })
}

const saveProjectTeams = async () => {
  if (!selectedProject.value) return
  savingTeams.value = true
  try {
    const payload = editableTeamBindings.value
      .filter(b => b.team_id)
      .map(b => {
        const repoBindings = {}
        for (const row of b.mappingRows || []) {
          if (row.repo && row.agent) {
            repoBindings[row.repo.trim()] = row.agent.trim()
          }
        }
        return {
          team_id: b.team_id,
          is_default: !!b.is_default,
          repo_bindings: repoBindings
        }
      })
    await api.put(`/projects/${selectedProject.value.id}/teams`, { teams: payload })
    ElMessage.success('项目 Team 绑定已保存')
    await loadProjectTeams()
  } catch (e) {
    ElMessage.error(e.message || '保存 Team 绑定失败')
  } finally {
    savingTeams.value = false
  }
}

const loadConsolidations = async () => {
  if (!selectedProject.value) return
  try {
    consolidations.value = (await api.get(`/projects/${selectedProject.value.id}/memory-consolidations`)) || []
  } catch (e) {
    ElMessage.error(e.message || '加载待审记忆提案失败')
  }
}

const approveConsolidation = async (run) => {
  if (!selectedProject.value) return
  try {
    await api.post(`/projects/${selectedProject.value.id}/memory-consolidations/${run.id}/approve`)
    ElMessage.success('提案已批准并入库至项目共享记忆（置信度 0.90）')
    await Promise.all([loadConsolidations(), loadMemories()])
  } catch (e) {
    ElMessage.error(e.message || '批准失败')
  }
}

const rejectConsolidation = async (run) => {
  if (!selectedProject.value) return
  try {
    await api.post(`/projects/${selectedProject.value.id}/memory-consolidations/${run.id}/reject`)
    ElMessage.success('已驳回该批次记忆提案')
    await loadConsolidations()
  } catch (e) {
    ElMessage.error(e.message || '驳回失败')
  }
}

const addRepoRow = () => {
  editableRepos.value.push({
    vcs_provider_id: vcsProviders.value[0]?.id || 0,
    repo_full_name: '',
    role_tag: '',
    default_branch: '',
    is_primary: editableRepos.value.length === 0
  })
}

const saveRepos = async () => {
  if (!selectedProject.value) return
  savingRepos.value = true
  try {
    const saved = await api.put(`/projects/${selectedProject.value.id}/repos`, { repos: editableRepos.value })
    const nextRepos = saved || []
    selectedProject.value.repos = nextRepos
    const inList = projects.value.find(p => p.id === selectedProject.value.id)
    if (inList) inList.repos = nextRepos
    editableRepos.value = nextRepos.map(r => ({ ...r }))
    ElMessage.success('仓库配置已保存')
  } catch (e) {
    ElMessage.error(e.message || '保存失败')
  } finally {
    savingRepos.value = false
  }
}

const submitCreateProj = async () => {
  try {
    const created = await api.post('/projects', newProj.value)
    ElMessage.success('项目已创建')
    showCreateProj.value = false
    newProj.value = { name: '', slug: '', kind: 'software', description: '' }
    await loadAll()
    const target = projects.value.find(p => p.id === created.id) || created
    selectProject(target)
  } catch (e) {
    ElMessage.error(e.message || '创建失败')
  }
}

const deleteCurrentProject = async () => {
  if (!selectedProject.value) return
  try {
    await ElMessageBox.confirm(`确认删除项目「${selectedProject.value.name}」及其全部 Mission 与共享记忆？`, '删除确认', { type: 'warning' })
    await api.delete(`/projects/${selectedProject.value.id}`)
    ElMessage.success('已删除')
    selectedProject.value = null
    await loadAll()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error(e.message || '删除失败')
  }
}

const submitCreateVCS = async () => {
  try {
    await api.post('/vcs-providers', newVCS.value)
    ElMessage.success('VCS 提供方已添加')
    newVCS.value = { name: '', driver: 'gitea', base_url: '' }
    vcsProviders.value = (await api.get('/vcs-providers')) || []
  } catch (e) {
    ElMessage.error(e.message || '添加失败')
  }
}

const deleteVCS = async (id) => {
  try {
    await api.delete(`/vcs-providers/${id}`)
    vcsProviders.value = (await api.get('/vcs-providers')) || []
    ElMessage.success('已删除')
  } catch (e) {
    ElMessage.error(e.message || '删除失败（可能仍有项目引用该提供方）')
  }
}

const loadMemories = async () => {
  if (!selectedProject.value) return
  const params = new URLSearchParams()
  if (memTierFilter.value) params.set('tier', memTierFilter.value)
  if (memIncludeStale.value) params.set('include_stale', 'true')
  try {
    if (memSearchQuery.value.trim()) {
      params.set('q', memSearchQuery.value.trim())
      const hits = await api.get(`/projects/${selectedProject.value.id}/memories/search?${params.toString()}`)
      memories.value = (hits || []).map(h => h.memory)
    } else {
      memories.value = (await api.get(`/projects/${selectedProject.value.id}/memories?${params.toString()}`)) || []
    }
  } catch (e) {
    ElMessage.error(e.message || '加载共享记忆失败')
  }
}

const openNewMemory = () => {
  memForm.value = { page_key: '', tier: 'core', title: '', summary: '', content_md: '', tagsText: '', pinned: false, allow_override_pinned: true }
  showMemDialog.value = true
}

const editMemory = (m) => {
  memForm.value = {
    page_key: m.page_key,
    tier: m.tier,
    title: m.title,
    summary: m.summary || '',
    content_md: m.content_md || '',
    tagsText: (m.tags || []).join(', '),
    pinned: !!m.pinned,
    allow_override_pinned: true
  }
  showMemDialog.value = true
}

const submitMemory = async () => {
  if (!selectedProject.value) return
  try {
    const tags = memForm.value.tagsText.split(/[,，]/).map(s => s.trim()).filter(Boolean)
    await api.post(`/projects/${selectedProject.value.id}/memories`, {
      page_key: memForm.value.page_key,
      tier: memForm.value.tier,
      title: memForm.value.title,
      summary: memForm.value.summary,
      content_md: memForm.value.content_md,
      tags,
      pinned: memForm.value.pinned,
      allow_override_pinned: memForm.value.allow_override_pinned
    })
    ElMessage.success('记忆已保存')
    showMemDialog.value = false
    loadMemories()
  } catch (e) {
    ElMessage.error(e.message || '保存失败')
  }
}

const confirmMemory = async (m) => {
  try {
    await api.post(`/projects/${selectedProject.value.id}/memories/${m.id}/confirm`, { pin: m.pinned })
    ElMessage.success('已确认过目（置信度提升至 0.90）')
    loadMemories()
  } catch (e) {
    ElMessage.error(e.message || '操作失败')
  }
}

const toggleStale = async (m) => {
  const next = m.status === 'stale' ? 'active' : 'stale'
  try {
    await api.post(`/projects/${selectedProject.value.id}/memories/${m.id}/status`, { status: next })
    ElMessage.success(next === 'stale' ? '已降权为 stale' : '已恢复活跃')
    loadMemories()
  } catch (e) {
    ElMessage.error(e.message || '操作失败')
  }
}

const openHistory = async (pageKey) => {
  historyPageKey.value = pageKey
  try {
    historyItems.value = (await api.get(`/projects/${selectedProject.value.id}/memories/history?page_key=${encodeURIComponent(pageKey)}`)) || []
    showHistoryDialog.value = true
  } catch (e) {
    ElMessage.error(e.message || '获取历史失败')
  }
}

onMounted(loadAll)
</script>

<style scoped>
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}
.btn-group {
  display: flex;
  gap: 6px;
}
.project-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.project-item {
  padding: 10px 12px;
  border: 1px solid #ebeef5;
  border-radius: 6px;
  cursor: pointer;
}
.project-item.active {
  border-color: #409eff;
  background-color: #ecf5ff;
}
.proj-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 4px;
}
.proj-sub {
  font-size: 12px;
  color: #909399;
}
.sub-slug {
  margin-left: 8px;
  color: #909399;
  font-size: 13px;
}
.toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 12px;
  flex-wrap: wrap;
  gap: 8px;
}
.hint {
  font-size: 12px;
  color: #909399;
}
.mem-filters {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.memory-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.mem-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 6px;
}
.mem-title-line {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.conf-text {
  font-size: 12px;
  color: #909399;
}
.mem-summary {
  margin: 4px 0 8px 0;
  color: #606266;
  font-size: 13px;
}
.mem-content {
  margin: 0;
  padding: 8px 10px;
  background: #f5f7fa;
  border-radius: 4px;
  white-space: pre-wrap;
  font-size: 12px;
  line-height: 1.5;
}
.mb-12 {
  margin-bottom: 12px;
}
.binding-list,
.consolidation-list,
.proposal-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.binding-card,
.consolidation-card {
  border: 1px solid #e4e7ed;
}
.binding-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.binding-left {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}
.repo-map-section {
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px dashed #ebeef5;
}
.repo-map-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 6px;
}
.mapping-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 6px;
  flex-wrap: wrap;
}
.arrow-sep {
  color: #909399;
}
.proposal-item {
  padding: 8px 10px;
  background: #fafafa;
  border-radius: 6px;
  border: 1px solid #ebeef5;
}
</style>
