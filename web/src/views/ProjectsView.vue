<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, errorMessage } from '../api'
import AppModal from '../components/AppModal.vue'
import { useConfirm } from '../composables/useConfirm'
import { useIsMobile } from '../composables/useIsMobile'
import { useToast } from '../composables/useToast'
import type { Project, ProjectInput } from '../types'
import { fmtDate, fmtMoney, fmtNum, projectStatusName, projectStatusTag } from '../utils/format'

interface ProjectForm {
  name: string
  board_count: number
  loss_ratio: number | ''
  needs_pcb: boolean
  needs_stencil: boolean
  other_cost: number
  note: string
}

const router = useRouter()
const isMobile = useIsMobile()
const { toast } = useToast()
const { confirmDialog } = useConfirm()

const projects = ref<Project[]>([])
const loading = ref(true)
const error = ref('')
const expanded = reactive(new Set<number>())

const createOpen = ref(false)
const form = reactive<ProjectForm>({
  name: '',
  board_count: 1,
  loss_ratio: '',
  needs_pcb: false,
  needs_stencil: false,
  other_cost: 0,
  note: '',
})

const projectIds = computed(() => new Set(projects.value.map((project) => project.id)))
const projectMap = computed(() => new Map(projects.value.map((project) => [project.id, project])))

function rootId(project: Project): number {
  let current = project
  const seen = new Set<number>()
  while (current.parent_project_id && projectIds.value.has(current.parent_project_id)) {
    if (seen.has(current.id)) return current.id
    seen.add(current.id)
    const parent = projectMap.value.get(current.parent_project_id)
    if (!parent) break
    current = parent
  }
  return current.id
}

const grouped = computed(() => {
  const roots: Project[] = []
  const children = new Map<number, Project[]>()
  for (const project of projects.value) {
    const root = rootId(project)
    if (root === project.id) {
      roots.push(project)
    } else {
      const list = children.get(root) ?? []
      list.push(project)
      children.set(root, list)
    }
  }
  return { roots, children }
})

async function load(showLoading = true): Promise<void> {
  if (showLoading) loading.value = true
  error.value = ''
  try {
    projects.value = await api.get<Project[]>('/projects')
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    if (showLoading) loading.value = false
  }
}

function toggle(id: number): void {
  if (expanded.has(id)) expanded.delete(id)
  else expanded.add(id)
}

function openCreate(): void {
  form.name = ''
  form.board_count = 1
  form.loss_ratio = ''
  form.needs_pcb = false
  form.needs_stencil = false
  form.other_cost = 0
  form.note = ''
  createOpen.value = true
}

async function saveProject(): Promise<void> {
  const payload: ProjectInput = {
    name: form.name.trim(),
    board_count: Math.max(1, Math.floor(Number(form.board_count || 1))),
    loss_ratio: form.loss_ratio === '' ? null : Number(form.loss_ratio),
    needs_pcb: form.needs_pcb,
    pcb_cost: 0,
    needs_stencil: form.needs_stencil,
    stencil_cost: 0,
    other_cost: Number(form.other_cost || 0),
    note: form.note.trim(),
  }
  const result = await api.post<{ id: number }>('/projects', payload)
  toast('项目已创建')
  void router.push(`/projects/${result.id}`)
}

async function removeProject(project: Project): Promise<void> {
  const ok = await confirmDialog(`确定删除草稿项目「${project.name}」？`, '删除项目')
  if (!ok) return
  try {
    await api.del(`/projects/${project.id}`)
    toast('项目已删除')
    await load(false)
  } catch (err) {
    toast(errorMessage(err), 'err')
  }
}

function openProject(project: Project): void {
  void router.push(`/projects/${project.id}`)
}

onMounted(() => load())
</script>

<template>
  <div>
    <div class="page-head">
      <h1>项目</h1>
      <span class="muted small">{{ projects.length }} 个</span>
      <span class="spacer"></span>
      <button class="btn primary" type="button" @click="openCreate">＋ 新建项目</button>
    </div>

    <div v-if="loading" class="loading">加载中…</div>
    <div v-else-if="error" class="danger-box">{{ error }}</div>
    <div v-else class="card">
      <div v-if="!grouped.roots.length" class="empty">还没有项目，点击右上角新建</div>

      <template v-else>
        <div v-if="!isMobile" class="desktop-only table-wrap">
          <table>
            <thead>
              <tr>
                <th>项目</th><th>状态</th><th class="num">板数</th><th class="num">损耗</th>
                <th class="num">条目</th><th class="num">成本</th><th>创建</th><th>操作</th>
              </tr>
            </thead>
            <tbody>
              <template v-for="root in grouped.roots" :key="root.id">
                <tr>
                  <td>
                    <b>{{ root.name }}</b>
                    <button
                      v-if="(grouped.children.get(root.id)?.length ?? 0) > 0"
                      class="btn sm ghost"
                      type="button"
                      style="margin-left: 8px"
                      @click="toggle(root.id)"
                    >
                      返单 {{ grouped.children.get(root.id)?.length }}
                      {{ expanded.has(root.id) ? '▾' : '▸' }}
                    </button>
                  </td>
                  <td>
                    <span class="tag" :class="projectStatusTag[root.status]">
                      {{ projectStatusName[root.status] || root.status }}
                    </span>
                  </td>
                  <td class="num">{{ fmtNum(root.board_count) }}</td>
                  <td class="num">{{ root.loss_ratio === null ? '全局' : root.loss_ratio + '%' }}</td>
                  <td class="num">{{ fmtNum(root.item_count) }}</td>
                  <td class="num">
                    <template v-if="root.status === 'draft' && root.estimated_cost_total > 0">
                      预计 {{ fmtMoney(root.estimated_cost_total) }}
                      <span class="sub">预计 {{ fmtMoney(root.estimated_cost_per_board) }}/块</span>
                    </template>
                    <template v-else>
                      {{ fmtMoney(root.cost_total) }}
                      <span class="sub">{{ fmtMoney(root.cost_per_board) }}/块</span>
                    </template>
                  </td>
                  <td class="small muted">{{ fmtDate(root.created_at) }}</td>
                  <td>
                    <div class="bar">
                      <button class="btn sm primary" type="button" @click="openProject(root)">打开</button>
                      <button
                        v-if="root.status === 'draft'"
                        class="btn sm danger"
                        type="button"
                        @click="removeProject(root)"
                      >
                        删
                      </button>
                    </div>
                  </td>
                </tr>
                <tr v-for="child in (grouped.children.get(root.id) ?? [])" v-show="expanded.has(root.id)" :key="child.id">
                  <td><span class="muted">└ </span><b>{{ child.name }}</b> <span class="tag gray">返单</span></td>
                  <td>
                    <span class="tag" :class="projectStatusTag[child.status]">
                      {{ projectStatusName[child.status] || child.status }}
                    </span>
                  </td>
                  <td class="num">{{ fmtNum(child.board_count) }}</td>
                  <td class="num">{{ child.loss_ratio === null ? '全局' : child.loss_ratio + '%' }}</td>
                  <td class="num">{{ fmtNum(child.item_count) }}</td>
                  <td class="num">
                    <template v-if="child.status === 'draft' && child.estimated_cost_total > 0">
                      预计 {{ fmtMoney(child.estimated_cost_total) }}
                      <span class="sub">预计 {{ fmtMoney(child.estimated_cost_per_board) }}/块</span>
                    </template>
                    <template v-else>
                      {{ fmtMoney(child.cost_total) }}
                      <span class="sub">{{ fmtMoney(child.cost_per_board) }}/块</span>
                    </template>
                  </td>
                  <td class="small muted">{{ fmtDate(child.created_at) }}</td>
                  <td>
                    <div class="bar">
                      <button class="btn sm primary" type="button" @click="openProject(child)">打开</button>
                      <button
                        v-if="child.status === 'draft'"
                        class="btn sm danger"
                        type="button"
                        @click="removeProject(child)"
                      >
                        删
                      </button>
                    </div>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>

        <div v-else class="mobile-only m-list">
          <template v-for="root in grouped.roots" :key="root.id">
            <div class="m-card">
              <div class="m-card-head">
                <div>
                  <div class="m-title">{{ root.name }}</div>
                  <div class="m-sub">创建于 {{ fmtDate(root.created_at) }}</div>
                </div>
                <span class="tag" :class="projectStatusTag[root.status]">
                  {{ projectStatusName[root.status] || root.status }}
                </span>
              </div>
              <div class="m-row"><span class="m-label">板数 / 损耗</span><span class="m-value">{{ fmtNum(root.board_count) }} / {{ root.loss_ratio === null ? '全局' : root.loss_ratio + '%' }}</span></div>
              <div class="m-row">
                <span class="m-label">条目 / 成本</span>
                <span class="m-value">
                  {{ fmtNum(root.item_count) }} /
                  <template v-if="root.status === 'draft' && root.estimated_cost_total > 0">
                    预计 {{ fmtMoney(root.estimated_cost_total) }} ({{ fmtMoney(root.estimated_cost_per_board) }}/块)
                  </template>
                  <template v-else>
                    {{ fmtMoney(root.cost_total) }} ({{ fmtMoney(root.cost_per_board) }}/块)
                  </template>
                </span>
              </div>
              <div class="m-actions">
                <button class="btn sm primary" type="button" @click="openProject(root)">打开</button>
                <button
                  v-if="(grouped.children.get(root.id)?.length ?? 0) > 0"
                  class="btn sm ghost"
                  type="button"
                  @click="toggle(root.id)"
                >
                  返单 {{ grouped.children.get(root.id)?.length }} {{ expanded.has(root.id) ? '▾' : '▸' }}
                </button>
                <button v-if="root.status === 'draft'" class="btn sm danger" type="button" @click="removeProject(root)">删</button>
              </div>
            </div>
            <div
              v-for="child in (grouped.children.get(root.id) ?? [])"
              v-show="expanded.has(root.id)"
              :key="child.id"
              class="m-card"
              style="margin-left: 14px"
            >
              <div class="m-card-head">
                <div>
                  <div class="m-title">└ {{ child.name }}</div>
                  <div class="m-sub">返单 · {{ fmtDate(child.created_at) }}</div>
                </div>
                <span class="tag" :class="projectStatusTag[child.status]">
                  {{ projectStatusName[child.status] || child.status }}
                </span>
              </div>
              <div class="m-row"><span class="m-label">板数 / 损耗</span><span class="m-value">{{ fmtNum(child.board_count) }} / {{ child.loss_ratio === null ? '全局' : child.loss_ratio + '%' }}</span></div>
              <div class="m-row">
                <span class="m-label">条目 / 成本</span>
                <span class="m-value">
                  {{ fmtNum(child.item_count) }} /
                  <template v-if="child.status === 'draft' && child.estimated_cost_total > 0">
                    预计 {{ fmtMoney(child.estimated_cost_total) }} ({{ fmtMoney(child.estimated_cost_per_board) }}/块)
                  </template>
                  <template v-else>
                    {{ fmtMoney(child.cost_total) }} ({{ fmtMoney(child.cost_per_board) }}/块)
                  </template>
                </span>
              </div>
              <div class="m-actions">
                <button class="btn sm primary" type="button" @click="openProject(child)">打开</button>
                <button v-if="child.status === 'draft'" class="btn sm danger" type="button" @click="removeProject(child)">删</button>
              </div>
            </div>
          </template>
        </div>
      </template>
    </div>

    <AppModal v-model="createOpen" title="新建项目" :on-ok="saveProject">
      <label class="f">
        项目名称
        <input v-model="form.name" type="text" placeholder="如：6.2寸USB机箱副屏" />
      </label>
      <div class="row2">
        <label class="f">
          制作块数
          <input v-model.number="form.board_count" type="number" min="1" step="1" />
        </label>
        <label class="f">
          损耗比 %
          <small class="muted">（留空用全局设置）</small>
          <input v-model.number="form.loss_ratio" type="number" min="0" step="0.1" />
        </label>
      </div>
      <label class="checkline">
        <input v-model="form.needs_pcb" type="checkbox" />
        需 PCB 打板（采购时再记录成本）
      </label>
      <label class="checkline">
        <input v-model="form.needs_stencil" type="checkbox" />
        需钢网（采购时再记录成本）
      </label>
      <label class="f">
        其他费用
        <small class="muted">（如邮费 / SMT 费，元）</small>
        <input v-model.number="form.other_cost" type="number" min="0" step="0.01" />
      </label>
      <label class="f">
        备注
        <input v-model="form.note" type="text" />
      </label>
    </AppModal>
  </div>
</template>
