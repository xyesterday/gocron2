<template>
  <el-dialog v-model="visible" title="Cron 表达式助手" width="760px" append-to-body>
    <el-alert type="info" :closable="false" show-icon style="margin-bottom: 12px"
      title="格式固定为 6 段: 秒 分 时 日 月 周(缺一不可)。例如 0 0 9 * * * 表示每天 9 点整。" />

    <el-tabs v-model="tab" @tab-change="applyTab">
      <el-tab-pane label="每隔 N" name="interval">
        每隔
        <el-input-number v-model="interval.n" :min="1" :max="59" size="small" @change="applyTab" />
        <el-select v-model="interval.unit" size="small" style="width: 90px" @change="applyTab">
          <el-option label="秒" value="s" />
          <el-option label="分钟" value="m" />
          <el-option label="小时" value="h" />
        </el-select>
        执行一次
        <div class="tip">间隔从整点/零点重新起算: 例如每 7 分钟会在 0、7、14 … 56 分触发, 下个小时又从 0 分开始。</div>
      </el-tab-pane>

      <el-tab-pane label="每天" name="daily">
        每天
        <el-time-picker v-model="daily.time" value-format="HH:mm:ss" size="small" :clearable="false" @change="applyTab" />
        执行
      </el-tab-pane>

      <el-tab-pane label="每周" name="weekly">
        <el-checkbox-group v-model="weekly.days" size="small" @change="applyTab">
          <el-checkbox-button v-for="d in weekdays" :key="d.value" :value="d.value">{{ d.label }}</el-checkbox-button>
        </el-checkbox-group>
        <div style="margin-top: 8px">
          的
          <el-time-picker v-model="weekly.time" value-format="HH:mm:ss" size="small" :clearable="false" @change="applyTab" />
          执行
        </div>
      </el-tab-pane>

      <el-tab-pane label="每月" name="monthly">
        每月
        <el-select v-model="monthly.days" multiple collapse-tags collapse-tags-tooltip size="small"
          style="width: 220px" placeholder="选择日期" @change="applyTab">
          <el-option v-for="d in 31" :key="d" :label="d + ' 号'" :value="d" />
        </el-select>
        的
        <el-time-picker v-model="monthly.time" value-format="HH:mm:ss" size="small" :clearable="false" @change="applyTab" />
        执行
        <div class="tip">没有 31 号的月份会自动跳过该月的这一天。</div>
      </el-tab-pane>

      <el-tab-pane label="手动编辑 / 粘贴" name="custom">
        <el-input v-model="pasted" placeholder="粘贴任意表达式, 自动清理不可见字符和全角字符, 例如: 0 0 9 * * *" @input="onPaste" />
      </el-tab-pane>
    </el-tabs>

    <el-divider content-position="left">6 段内容(可直接修改)</el-divider>
    <el-row :gutter="8">
      <el-col v-for="(f, i) in fieldMeta" :key="i" :span="4">
        <div class="field-label">{{ f.name }}</div>
        <el-input v-model="parts[i]" size="default" :placeholder="f.placeholder" @input="onPartInput" />
        <div class="field-range">{{ f.range }}</div>
      </el-col>
    </el-row>
    <div class="tip">
      写法: <code>*</code> 每个 · <code>*/5</code> 每 5 · <code>1,3,5</code> 列表 · <code>9-17</code> 范围 · <code>9-17/2</code> 范围内每 2。
      周: 0 和 7 都是周日。
    </div>
    <el-alert v-if="dayWeekBoth" type="warning" :closable="false" show-icon style="margin-top: 8px"
      title="「日」和「周」同时指定了具体值时, 满足其中任意一个就会触发(而不是同时满足)。通常应有一个保持为 *。" />

    <el-divider content-position="left">预览</el-divider>
    <el-alert v-if="pasteWarn" type="warning" :closable="false" show-icon :title="pasteWarn" style="margin-bottom: 8px" />
    <div v-loading="loading" style="min-height: 60px">
      <template v-if="preview">
        <el-alert v-if="preview.valid" type="success" :closable="false" show-icon title="表达式有效" />
        <el-alert v-else type="error" :closable="false" show-icon :title="preview.error || '表达式无效'" />
        <el-table v-if="preview.fields.length" :data="preview.fields" size="small" style="margin-top: 8px">
          <el-table-column prop="name" label="段" width="60" />
          <el-table-column prop="value" label="内容" width="120" />
          <el-table-column prop="desc" label="含义" />
        </el-table>
        <div v-if="preview.valid" style="margin-top: 8px">
          接下来 {{ preview.next.length }} 次执行时间(服务器时间):
          <div v-for="t in preview.next" :key="t" class="next-time">{{ t }}</div>
        </div>
      </template>
    </div>

    <template #footer>
      <span class="result">{{ spec }}</span>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :disabled="!(preview && preview.valid)" @click="use">使用此表达式</el-button>
    </template>
  </el-dialog>
</template>

<script>
import httpClient from '../utils/httpClient'
import { normalizeCron } from '../utils/cron'

const DEFAULT_SPEC = '0 0 9 * * *'

export default {
  props: ['modelValue', 'spec0'],
  emits: ['update:modelValue', 'use'],
  data () {
    return {
      tab: 'daily',
      parts: DEFAULT_SPEC.split(' '),
      pasted: '',
      pasteWarn: '',
      preview: null,
      loading: false,
      seq: 0,
      timer: null,
      interval: { n: 5, unit: 'm' },
      daily: { time: '09:00:00' },
      weekly: { days: [1, 2, 3, 4, 5], time: '09:00:00' },
      monthly: { days: [1], time: '09:00:00' },
      weekdays: [
        { label: '周一', value: 1 }, { label: '周二', value: 2 }, { label: '周三', value: 3 },
        { label: '周四', value: 4 }, { label: '周五', value: 5 }, { label: '周六', value: 6 },
        { label: '周日', value: 0 }
      ],
      fieldMeta: [
        { name: '秒', placeholder: '0', range: '0-59' },
        { name: '分', placeholder: '0', range: '0-59' },
        { name: '时', placeholder: '9', range: '0-23' },
        { name: '日', placeholder: '*', range: '1-31' },
        { name: '月', placeholder: '*', range: '1-12' },
        { name: '周', placeholder: '*', range: '0-6' }
      ]
    }
  },
  computed: {
    visible: {
      get () { return this.modelValue },
      set (v) { this.$emit('update:modelValue', v) }
    },
    spec () {
      return this.parts.map(p => (p || '').trim()).join(' ')
    },
    dayWeekBoth () {
      const free = v => ['*', '?', ''].includes((v || '').trim())
      return !free(this.parts[3]) && !free(this.parts[5])
    }
  },
  watch: {
    modelValue (open) {
      if (!open) return
      const s = normalizeCron(this.spec0)
      const arr = s.split(' ')
      this.parts = arr.length === 6 ? arr : DEFAULT_SPEC.split(' ')
      this.pasted = ''
      this.requestPreview()
    }
  },
  methods: {
    hms (t) {
      const [h, m, s] = (t || '09:00:00').split(':').map(x => String(parseInt(x, 10)))
      return [s, m, h]
    },
    applyTab () {
      let p
      if (this.tab === 'interval') {
        const n = this.interval.n || 1
        if (this.interval.unit === 's') p = [`*/${n}`, '*', '*', '*', '*', '*']
        else if (this.interval.unit === 'm') p = ['0', `*/${n}`, '*', '*', '*', '*']
        else p = ['0', '0', `*/${n}`, '*', '*', '*']
      } else if (this.tab === 'daily') {
        p = [...this.hms(this.daily.time), '*', '*', '*']
      } else if (this.tab === 'weekly') {
        const days = [...this.weekly.days].sort((a, b) => a - b)
        p = [...this.hms(this.weekly.time), '*', '*', days.length ? days.join(',') : '*']
      } else if (this.tab === 'monthly') {
        const days = [...this.monthly.days].sort((a, b) => a - b)
        p = [...this.hms(this.monthly.time), days.length ? days.join(',') : '*', '*', '*']
      } else {
        return
      }
      this.parts = p
      this.requestPreview()
    },
    onPartInput () {
      this.pasteWarn = ''
      this.requestPreview()
    },
    onPaste (text) {
      const s = normalizeCron(text)
      const arr = s ? s.split(' ') : []
      this.pasteWarn = arr.length > 0 && arr.length !== 6
        ? `粘贴的内容有 ${arr.length} 段, 必须正好 6 段(秒 分 时 日 月 周)`
        : ''
      if (arr.length) {
        const p = arr.slice(0, 6)
        while (p.length < 6) p.push('')
        this.parts = p
      }
      this.requestPreview()
    },
    requestPreview () {
      clearTimeout(this.timer)
      this.timer = setTimeout(() => {
        const mine = ++this.seq
        this.loading = true
        httpClient.get('/task/cron/preview', { spec: this.spec }, (data) => {
          if (mine !== this.seq) return // 丢弃过期的响应
          this.preview = data
          this.loading = false
        })
        // 请求失败(网络错误等)时 loading 由下一次请求或关闭对话框重置
        setTimeout(() => { if (mine === this.seq) this.loading = false }, 3000)
      }, 250)
    },
    use () {
      this.$emit('use', (this.preview && this.preview.normalized) || this.spec)
      this.visible = false
    }
  }
}
</script>

<style scoped>
.tip {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  margin-top: 6px;
}
.field-label {
  font-weight: bold;
  text-align: center;
  margin-bottom: 4px;
}
.field-range {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  text-align: center;
}
.next-time {
  font-family: monospace;
  margin-left: 12px;
}
.result {
  font-family: monospace;
  margin-right: 16px;
  color: var(--el-text-color-secondary);
}
code {
  background: var(--el-fill-color);
  padding: 0 4px;
  border-radius: 3px;
}
</style>
