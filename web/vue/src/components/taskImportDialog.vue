<template>
  <el-dialog v-model="visible" title="导入任务" width="760px" top="6vh" append-to-body @closed="reset">
    <el-upload drag :auto-upload="false" :show-file-list="false" accept=".json,application/json" :on-change="onFile">
      <el-icon class="el-icon--upload"><UploadFilled /></el-icon>
      <div class="el-upload__text">把导出的 .json 文件拖到这里, 或 <em>点击选择文件</em></div>
    </el-upload>

    <template v-if="file">
      <div class="file-info">
        <b>{{ file.name }}</b>
        <span v-if="meta"> · 导出时间 {{ meta.exported_at }} · {{ meta.tasks }} 个任务 · {{ meta.hosts }} 个节点
          <span v-if="meta.notifications"> · 含通知设置</span></span>
        <span v-else class="bad"> · 不是有效的 gocron2 导出文件</span>
      </div>

      <el-form v-if="meta" label-width="110px" size="small" style="margin-top: 10px">
        <el-form-item label="重名任务">
          <el-radio-group v-model="onConflict" @change="preview">
            <el-radio value="skip">跳过(保留现有任务)</el-radio>
            <el-radio value="rename">重命名后导入(名称加后缀 -导入)</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="导入后状态">
          <el-radio-group v-model="disableAll" @change="preview">
            <el-radio :value="false">保持原状态(启用的立即开始调度)</el-radio>
            <el-radio :value="true">全部导入为停止状态</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="通知设置" v-if="meta.notifications">
          <el-checkbox v-model="notifications" :disabled="!$store.getters.user.isSuperAdmin" @change="preview">
            同时导入通知设置(邮件服务器、收件人、Slack、Webhook)
          </el-checkbox>
          <div class="hint" v-if="!$store.getters.user.isSuperAdmin">通知设置属于系统设置, 只有超级管理员可以导入。</div>
          <div class="hint" v-else>已存在的收件人/频道不会重复创建; 文件里的服务器地址、URL、模板会覆盖当前配置。</div>
        </el-form-item>
      </el-form>

      <div v-if="report" v-loading="loading">
        <el-alert :type="report.tasks_create > 0 ? 'success' : 'warning'" :closable="false" show-icon
          :title="summary" />
        <el-alert v-for="(w, i) in report.warnings" :key="i" type="warning" :closable="false" show-icon
          :title="w" style="margin-top: 6px" />
        <el-table :data="report.items" size="small" max-height="260" style="margin-top: 8px">
          <el-table-column prop="name" label="任务" min-width="160" show-overflow-tooltip />
          <el-table-column label="结果" width="130">
            <template #default="scope">
              <el-tag :type="tagType(scope.row.action)" size="small">{{ actionText(scope.row.action) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="说明" min-width="200" show-overflow-tooltip>
            <template #default="scope">
              <span v-if="scope.row.action === 'rename'">将命名为「{{ scope.row.new_name }}」</span>
              <span v-else>{{ scope.row.message }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </template>

    <template #footer>
      <el-button @click="visible = false">{{ done ? '关闭' : '取消' }}</el-button>
      <el-button type="primary" :disabled="!canImport" :loading="importing" @click="doImport">
        确认导入{{ report && !done ? ` ${report.tasks_create} 个任务` : '' }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script>
import taskService from '../api/task'

export default {
  props: ['modelValue'],
  emits: ['update:modelValue', 'done'],
  data () {
    return {
      file: null,
      text: '',
      meta: null,
      onConflict: 'skip',
      disableAll: false,
      notifications: true,
      report: null,
      loading: false,
      importing: false,
      done: false,
      seq: 0
    }
  },
  computed: {
    visible: {
      get () { return this.modelValue },
      set (v) { this.$emit('update:modelValue', v) }
    },
    canImport () {
      return !!this.report && this.report.dry_run && !this.done && this.report.tasks_create > 0 && !this.loading
    },
    summary () {
      const r = this.report
      const parts = []
      parts.push(r.dry_run ? `预览: 将创建 ${r.tasks_create} 个任务` : `导入完成: 已创建 ${r.tasks_create} 个任务`)
      if (r.tasks_skip) parts.push(`跳过 ${r.tasks_skip}`)
      if (r.tasks_error) parts.push(`失败 ${r.tasks_error}`)
      if (r.hosts_create) parts.push(`新建节点 ${r.hosts_create}`)
      if (r.hosts_existing) parts.push(`复用已有节点 ${r.hosts_existing}`)
      if (r.dry_run && r.enabled_count) parts.push(`其中 ${r.enabled_count} 个主任务导入后会立即开始调度`)
      if (r.notifications_applied) parts.push(r.dry_run ? '将导入通知设置' : '已导入通知设置')
      return parts.join(' · ')
    }
  },
  methods: {
    reset () {
      this.file = null
      this.text = ''
      this.meta = null
      this.report = null
      this.done = false
      this.importing = false
    },
    onFile (uploadFile) {
      const raw = uploadFile.raw
      this.file = { name: raw.name }
      this.report = null
      this.done = false
      const reader = new FileReader()
      reader.onload = () => {
        this.text = String(reader.result || '')
        try {
          const doc = JSON.parse(this.text)
          if (doc.format !== 'gocron2-export') throw new Error('bad format')
          this.meta = {
            exported_at: doc.exported_at,
            tasks: (doc.tasks || []).length,
            hosts: (doc.hosts || []).length,
            notifications: !!doc.notifications
          }
          this.notifications = !!doc.notifications && this.$store.getters.user.isSuperAdmin
          this.preview()
        } catch (e) {
          this.meta = null
        }
      }
      reader.readAsText(raw, 'utf-8')
    },
    params (dryRun) {
      return {
        data: this.text,
        dry_run: dryRun ? 1 : 0,
        on_conflict: this.onConflict,
        disable_all: this.disableAll ? 1 : 0,
        notifications: this.notifications ? 1 : 0
      }
    },
    // 预览: 只检查, 不写入任何数据
    preview () {
      if (!this.text || !this.meta) return
      const mine = ++this.seq
      this.loading = true
      this.done = false
      taskService.importTasks(this.params(true), (rep) => {
        if (mine !== this.seq) return
        this.report = rep
        this.loading = false
      })
      setTimeout(() => { if (mine === this.seq) this.loading = false }, 15000)
    },
    doImport () {
      this.importing = true
      taskService.importTasks(this.params(false), (rep) => {
        this.importing = false
        this.report = rep
        this.done = true
        this.$message.success(`导入完成: 创建 ${rep.tasks_create} 个任务`)
        this.$emit('done')
      })
      setTimeout(() => { this.importing = false }, 30000)
    },
    actionText (a) {
      return { create: '将创建', rename: '重命名后创建', skip: '跳过', error: '有问题, 不导入' }[a] || a
    },
    tagType (a) {
      return { create: 'success', rename: 'warning', skip: 'info', error: 'danger' }[a] || 'info'
    }
  }
}
</script>

<style scoped>
.file-info {
  margin-top: 12px;
  font-size: 13px;
}
.bad {
  color: var(--el-color-danger);
}
.hint {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  width: 100%;
}
</style>
