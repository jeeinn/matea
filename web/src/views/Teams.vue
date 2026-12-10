<template>
  <div class="teams-page">
    <el-row :gutter="16">
      <!-- 左侧：Team 模板列表 -->
      <el-col :span="8">
        <el-card>
          <template #header>
            <div class="card-header">
              <span>团队与流程模板（Teams）</span>
              <div class="btn-group">
                <el-button size="small" type="success" plain :loading="creatingPreset" @click="createStandardRDPreset">
                  一键标准研发流
                </el-button>
                <el-button size="small" type="primary" @click="openCreateTeam">新建模板</el-button>
              </div>
            </div>
          </template>

          <el-empty v-if="teams.length === 0" description="暂无 Team 模板，点击上方「一键标准研发流」快速生成" />
          <div v-else class="team-list">
            <div
              v-for="t in teams"
              :key="t.id"
              :class="['team-item', { active: selectedTeam?.id === t.id }]"
              @click="selectTeam(t)"
            >
              <div class="team-head">
                <strong>{{ t.name }}</strong>
                <el-tag size="small" :type="categoryTagType(t.category)">{{ categoryLabel(t.category) }}</el-tag>
              </div>
              <div class="team-sub">
                <span>{{ parseNodes(t.workflow_spec).length }} 个流程节点</span>
                <span v-if="t.description"> · {{ t.description }}</span>
              </div>
            </div>
          </div>
        </el-card>
      </el-col>

      <!-- 右侧：流程节点可视化编排器 -->
      <el-col :span="16">
        <el-card v-if="!selectedTeam">
          <el-empty description="请选择左侧 Team 模板进行节点编排，或点击「一键标准研发流」创建预设" />
        </el-card>

        <el-card v-else>
          <template #header>
            <div class="card-header">
              <div>
                <strong>{{ editForm.name }}</strong>
                <el-tag size="small" effect="plain" class="ml-8">{{ editForm.mode }}</el-tag>
              </div>
              <div class="btn-group">
                <el-button size="small" type="primary" :loading="saving" @click="saveTeam">保存模板</el-button>
                <el-button size="small" type="danger" plain @click="deleteCurrentTeam">删除</el-button>
              </div>
            </div>
          </template>

          <el-form :model="editForm" label-width="90px" size="small" class="mb-16">
            <el-row :gutter="12">
              <el-col :span="12">
                <el-form-item label="模板名称" required>
                  <el-input v-model="editForm.name" />
                </el-form-item>
              </el-col>
              <el-col :span="12">
                <el-form-item label="业务分类">
                  <el-select v-model="editForm.category" style="width: 100%">
                    <el-option label="研发流水线 (rd_pipeline)" value="rd_pipeline" />
                    <el-option label="故障快修 (bugfix)" value="bugfix" />
                    <el-option label="市场调研 (research)" value="research" />
                    <el-option label="内容/PPT (content)" value="content" />
                    <el-option label="自定义 (custom)" value="custom" />
                  </el-select>
                </el-form-item>
              </el-col>
            </el-row>
            <el-form-item label="模板说明">
              <el-input v-model="editForm.description" placeholder="描述该 Team 适用的研发或业务场景" />
            </el-form-item>
          </el-form>

          <!-- 流程节点编排区 -->
          <div class="section-bar">
            <strong>流程节点编排（按序推进）</strong>
            <div class="btn-group">
              <el-button size="small" @click="addNode('single_agent')">+ 单 Agent 节点</el-button>
              <el-button size="small" type="warning" plain @click="addNode('human_gate')">+ 人工审批门禁</el-button>
              <el-button size="small" type="success" plain @click="addNode('parallel_work_items')">+ 分仓并行开发</el-button>
            </div>
          </div>

          <el-empty v-if="editableNodes.length === 0" description="暂无流程节点，请点击上方按钮添加" />
          <div v-else class="node-list">
            <el-card v-for="(node, idx) in editableNodes" :key="idx" shadow="never" class="node-card">
              <div class="node-card-head">
                <div class="node-title-group">
                  <el-tag size="small" effect="dark" :type="nodeTypeTag(node.type)">
                    #{{ idx + 1 }} {{ nodeTypeLabel(node.type) }}
                  </el-tag>
                  <code>{{ node.key || '(未命名 key)' }}</code>
                </div>
                <div class="btn-group">
                  <el-button size="small" link :disabled="idx === 0" @click="moveNode(idx, -1)">上移</el-button>
                  <el-button size="small" link :disabled="idx === editableNodes.length - 1" @click="moveNode(idx, 1)">下移</el-button>
                  <el-button size="small" link type="danger" @click="editableNodes.splice(idx, 1)">移除</el-button>
                </div>
              </div>

              <el-row :gutter="10" class="mt-8">
                <el-col :span="8">
                  <div class="field-label">节点标识 (key)</div>
                  <el-input v-model="node.key" size="small" placeholder="architect_analyze" />
                </el-col>
                <el-col :span="8">
                  <div class="field-label">显示名称</div>
                  <el-input v-model="node.name" size="small" placeholder="架构与影响分析" />
                </el-col>
                <el-col :span="8">
                  <div class="field-label">节点类型</div>
                  <el-select v-model="node.type" size="small" style="width: 100%">
                    <el-option label="单 Agent (single_agent)" value="single_agent" />
                    <el-option label="人工门禁 (human_gate)" value="human_gate" />
                    <el-option label="分仓并行写 PR (parallel_work_items)" value="parallel_work_items" />
                  </el-select>
                </el-col>
              </el-row>

              <el-row v-if="node.type !== 'human_gate'" :gutter="10" class="mt-8">
                <el-col :span="8">
                  <div class="field-label">绑定 Agent（可选）</div>
                  <el-select v-model="node.agent_id" size="small" clearable placeholder="按角色自动匹配" style="width: 100%">
                    <el-option v-for="a in agents" :key="a.id" :label="`${a.name} (${a.role})`" :value="a.id" />
                  </el-select>
                </el-col>
                <el-col :span="8">
                  <div class="field-label">默认角色 (role_hint)</div>
                  <el-select v-model="node.role_hint" size="small" clearable placeholder="自动" style="width: 100%">
                    <el-option label="analyze (分析/架构)" value="analyze" />
                    <el-option label="coder (研发/修复)" value="coder" />
                    <el-option label="review (审查)" value="review" />
                  </el-select>
                </el-col>
                <el-col :span="8" v-if="node.type === 'single_agent'">
                  <div class="field-label">产出文档键 (output_doc)</div>
                  <el-input v-model="node.output_doc" size="small" placeholder="shared_brief" />
                </el-col>
                <el-col :span="8" v-else>
                  <div class="field-label">任务类型 (task_type)</div>
                  <el-input v-model="node.task_type" size="small" placeholder="solve_issue" />
                </el-col>
              </el-row>

              <div v-if="node.type !== 'human_gate'" class="mt-8">
                <div class="field-label">节点提示词补充 (prompt_hint)</div>
                <el-input v-model="node.prompt_hint" size="small" placeholder="补充本节点的交付规范或关注重点" />
              </div>
            </el-card>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <!-- 新建 Team 弹窗 -->
    <el-dialog v-model="showCreateDialog" title="新建 Team 模板" width="520px">
      <el-form :model="createForm" label-width="90px">
        <el-form-item label="预设模板">
          <el-select v-model="createForm.preset" clearable placeholder="空白自定义（或选内置预设）" style="width: 100%">
            <el-option v-for="p in presets" :key="p.key" :label="`${p.name} — ${p.description}`" :value="p.key" />
          </el-select>
        </el-form-item>
        <el-form-item label="模板名称" required>
          <el-input v-model="createForm.name" placeholder="例如：全栈标准研发流" />
        </el-form-item>
        <el-form-item label="业务分类">
          <el-select v-model="createForm.category" style="width: 100%">
            <el-option label="研发流水线 (rd_pipeline)" value="rd_pipeline" />
            <el-option label="故障快修 (bugfix)" value="bugfix" />
            <el-option label="市场调研 (research)" value="research" />
            <el-option label="内容/PPT (content)" value="content" />
            <el-option label="自定义 (custom)" value="custom" />
          </el-select>
        </el-form-item>
        <el-form-item label="说明">
          <el-input v-model="createForm.description" type="textarea" :rows="3" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showCreateDialog = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="submitCreateTeam">创建</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '../api'

const teams = ref([])
const presets = ref([])
const agents = ref([])
const selectedTeam = ref(null)
const editForm = ref({ name: '', category: 'rd_pipeline', mode: 'workflow', description: '' })
const editableNodes = ref([])
const saving = ref(false)
const creatingPreset = ref(false)

const showCreateDialog = ref(false)
const creating = ref(false)
const createForm = ref({ preset: 'standard_rd', name: '', category: 'rd_pipeline', description: '' })

const categoryLabel = (c) => ({
  rd_pipeline: '研发流',
  bugfix: '快修流',
  research: '调研流',
  content: '内容流',
  custom: '自定义'
}[c] || c || '研发流')

const categoryTagType = (c) => ({
  rd_pipeline: 'primary',
  bugfix: 'danger',
  research: 'success',
  content: 'warning',
  custom: 'info'
}[c] || 'info')

const nodeTypeLabel = (t) => ({
  single_agent: '单 Agent',
  human_gate: '人工审批',
  parallel_work_items: '分仓并行写 PR'
}[t] || t)

const nodeTypeTag = (t) => ({
  single_agent: 'primary',
  human_gate: 'warning',
  parallel_work_items: 'success'
}[t] || 'info')

const parseNodes = (raw) => {
  try {
    const obj = typeof raw === 'string' ? JSON.parse(raw || '{}') : (raw || {})
    return Array.isArray(obj.nodes) ? obj.nodes : []
  } catch {
    return []
  }
}

const loadAll = async () => {
  try {
    const [teamList, presetList, agentList] = await Promise.all([
      api.get('/teams'),
      api.get('/teams/presets'),
      api.get('/agents')
    ])
    teams.value = teamList || []
    presets.value = presetList || []
    agents.value = agentList || []
    if (selectedTeam.value) {
      const refreshed = teams.value.find(t => t.id === selectedTeam.value.id)
      if (refreshed) {
        selectTeam(refreshed)
        return
      }
    }
    if (teams.value.length > 0) {
      selectTeam(teams.value[0])
    } else {
      selectedTeam.value = null
    }
  } catch (e) {
    ElMessage.error(e.message || '加载 Team 列表失败')
  }
}

const selectTeam = (t) => {
  selectedTeam.value = t
  editForm.value = {
    name: t.name,
    category: t.category || 'rd_pipeline',
    mode: t.mode || 'workflow',
    description: t.description || ''
  }
  editableNodes.value = parseNodes(t.workflow_spec).map(n => ({
    key: n.key || '',
    name: n.name || '',
    type: n.type || 'single_agent',
    agent_id: n.agent_id || undefined,
    role_hint: n.role_hint || '',
    task_type: n.task_type || '',
    output_doc: n.output_doc || '',
    prompt_hint: n.prompt_hint || ''
  }))
}

const createStandardRDPreset = async () => {
  creatingPreset.value = true
  try {
    const baseName = '标准研发流'
    const exists = teams.value.some(t => t.name === baseName)
    const name = exists ? `${baseName}-${teams.value.length + 1}` : baseName
    const created = await api.post('/teams', { preset: 'standard_rd', name })
    ElMessage.success(`已生成「${created.name}」`)
    await loadAll()
    const target = teams.value.find(t => t.id === created.id) || created
    selectTeam(target)
  } catch (e) {
    ElMessage.error(e.message || '生成预设失败')
  } finally {
    creatingPreset.value = false
  }
}

const openCreateTeam = () => {
  createForm.value = { preset: 'standard_rd', name: '', category: 'rd_pipeline', description: '' }
  showCreateDialog.value = true
}

const submitCreateTeam = async () => {
  if (!createForm.value.name.trim()) {
    ElMessage.warning('请填写 Team 名称')
    return
  }
  creating.value = true
  try {
    const created = await api.post('/teams', createForm.value)
    ElMessage.success('Team 模板已创建')
    showCreateDialog.value = false
    await loadAll()
    const target = teams.value.find(t => t.id === created.id) || created
    selectTeam(target)
  } catch (e) {
    ElMessage.error(e.message || '创建失败')
  } finally {
    creating.value = false
  }
}

const addNode = (type) => {
  const idx = editableNodes.value.length + 1
  if (type === 'human_gate') {
    editableNodes.value.push({
      key: `gate_${idx}`,
      name: '人工审批门禁',
      type: 'human_gate'
    })
  } else if (type === 'parallel_work_items') {
    editableNodes.value.push({
      key: `parallel_dev_${idx}`,
      name: '分仓并行开发提 PR',
      type: 'parallel_work_items',
      role_hint: 'coder',
      task_type: 'solve_issue',
      prompt_hint: '按契约完成目标仓代码变更并提 PR'
    })
  } else {
    editableNodes.value.push({
      key: `analyze_${idx}`,
      name: '单 Agent 分析节点',
      type: 'single_agent',
      role_hint: 'analyze',
      task_type: 'mission_analyze',
      output_doc: 'shared_brief',
      prompt_hint: ''
    })
  }
}

const moveNode = (idx, delta) => {
  const next = idx + delta
  if (next < 0 || next >= editableNodes.value.length) return
  const arr = [...editableNodes.value]
  const tmp = arr[idx]
  arr[idx] = arr[next]
  arr[next] = tmp
  editableNodes.value = arr
}

const saveTeam = async () => {
  if (!selectedTeam.value) return
  saving.value = true
  try {
    const nodes = editableNodes.value.map(n => ({
      key: (n.key || '').trim(),
      name: (n.name || '').trim(),
      type: n.type,
      agent_id: n.agent_id ? Number(n.agent_id) : 0,
      role_hint: n.role_hint || '',
      task_type: n.task_type || '',
      output_doc: n.output_doc || '',
      prompt_hint: n.prompt_hint || ''
    }))
    const updated = await api.put(`/teams/${selectedTeam.value.id}`, {
      name: editForm.value.name,
      category: editForm.value.category,
      mode: editForm.value.mode,
      description: editForm.value.description,
      workflow_spec: { nodes }
    })
    ElMessage.success('Team 模板已保存')
    await loadAll()
    const target = teams.value.find(t => t.id === updated.id) || updated
    selectTeam(target)
  } catch (e) {
    ElMessage.error(e.message || '保存失败')
  } finally {
    saving.value = false
  }
}

const deleteCurrentTeam = async () => {
  if (!selectedTeam.value) return
  try {
    await ElMessageBox.confirm(`确认删除 Team 模板「${selectedTeam.value.name}」？已关联项目的绑定将被一并移除。`, '删除确认', { type: 'warning' })
    await api.delete(`/teams/${selectedTeam.value.id}`)
    ElMessage.success('已删除')
    selectedTeam.value = null
    await loadAll()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error(e.message || '删除失败')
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
  flex-wrap: wrap;
}
.btn-group {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.team-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.team-item {
  padding: 10px 12px;
  border: 1px solid #ebeef5;
  border-radius: 6px;
  cursor: pointer;
}
.team-item.active {
  border-color: #409eff;
  background-color: #ecf5ff;
}
.team-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 4px;
}
.team-sub {
  font-size: 12px;
  color: #909399;
}
.section-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 12px;
  padding-top: 8px;
  border-top: 1px solid #ebeef5;
  flex-wrap: wrap;
  gap: 8px;
}
.node-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.node-card {
  border: 1px solid #e4e7ed;
}
.node-card-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.node-title-group {
  display: flex;
  align-items: center;
  gap: 8px;
}
.field-label {
  font-size: 12px;
  color: #606266;
  margin-bottom: 4px;
}
.ml-8 { margin-left: 8px; }
.mt-8 { margin-top: 8px; }
.mb-16 { margin-bottom: 16px; }
</style>
