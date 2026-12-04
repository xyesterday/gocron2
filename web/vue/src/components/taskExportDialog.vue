<template>
  <el-dialog v-model="visible" title="导出任务" width="520px" append-to-body>
    <el-form label-width="90px">
      <el-form-item label="导出范围">
        <el-radio-group v-model="scope">
          <el-radio value="selected" :disabled="selectedIds.length === 0">选中的任务 ({{ selectedIds.length }})</el-radio>
          <el-radio value="all">全部任务</el-radio>
        </el-radio-group>
      </el-form-item>
      <el-form-item label="通知设置">
        <el-checkbox v-model="notifications">同时导出通知设置(邮件收件人、Slack 频道、Webhook)</el-checkbox>
      </el-form-item>
      <el-form-item label="SMTP 密码" v-if="notifications && $store.getters.user.isSuperAdmin">
        <el-checkbox v-model="smtpPassword">包含 SMTP 密码</el-checkbox>
        <div class="warn">⚠ 勾选后文件里是明文密码, 请妥善保管, 迁移完成后及时删除文件。</div>
      </el-form-item>
    </el-form>
    <el-alert type="info" :closable="false" show-icon
      title="导出的是任务配置(含节点、依赖关系、通知接收者), 不包含执行日志和用户账号。选中主任务时, 它依赖的子任务会自动一并导出。" />
    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="loading" @click="doExport">导出为 JSON 文件</el-button>
    </template>
  </el-dialog>
</template>

<script>
import taskService from '../api/task'

const pad = n => String(n).padStart(2, '0')

export default {
  props: ['modelValue', 'selectedIds'],
  emits: ['update:modelValue'],
  data () {
    return { scope: 'all', notifications: true, smtpPassword: false, loading: false }
  },
  computed: {
    visible: {
      get () { return this.modelValue },
      set (v) { this.$emit('update:modelValue', v) }
    }
  },
  watch: {
    modelValue (open) {
      if (open) {
        this.scope = this.selectedIds.length > 0 ? 'selected' : 'all'
        this.smtpPassword = false
      }
    }
  },
  methods: {
    doExport () {
      this.loading = true
      const params = {
        ids: this.scope === 'selected' ? this.selectedIds.join(',') : '',
        notifications: this.notifications ? 1 : 0,
        smtp_password: this.notifications && this.smtpPassword ? 1 : 0
      }
      taskService.exportTasks(params, (doc) => {
        this.loading = false
        const d = new Date()
        const name = `gocron2-tasks-${d.getFullYear()}${pad(d.getMonth() + 1)}${pad(d.getDate())}-${pad(d.getHours())}${pad(d.getMinutes())}${pad(d.getSeconds())}.json`
        const blob = new Blob([JSON.stringify(doc, null, 2)], { type: 'application/json' })
        const a = document.createElement('a')
        a.href = URL.createObjectURL(blob)
        a.download = name
        document.body.appendChild(a)
        a.click()
        document.body.removeChild(a)
        URL.revokeObjectURL(a.href)
        this.$message.success(`已导出 ${doc.tasks.length} 个任务、${doc.hosts.length} 个节点: ${name}`)
        this.visible = false
      })
      setTimeout(() => { this.loading = false }, 15000)
    }
  }
}
</script>

<style scoped>
.warn {
  color: var(--el-color-danger);
  font-size: 12px;
  line-height: 1.6;
  width: 100%;
}
</style>
