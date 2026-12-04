<script setup>
import taskResult from '../taskResult.vue'
</script>
<template>
  <el-dialog v-model="visible" width="900px" top="6vh" append-to-body @closed="stopTimer">
    <template #header>
      <span>执行结果</span>
      <span v-if="log" style="margin-left: 12px">
        <taskResult :modelValue="log.status"></taskResult>
      </span>
      <el-tag v-if="running" type="primary" effect="plain" style="margin-left: 8px">
        <el-icon class="is-loading" style="vertical-align: middle"><Loading /></el-icon>
        实时刷新中
      </el-tag>
    </template>
    <div v-if="log" class="meta">
      <div><b>命令:</b> {{ log.command }}</div>
      <div v-if="log.hostname"><b>节点:</b> {{ log.hostname.split('\n').join('、') }}</div>
      <div>
        <b>开始:</b> {{ $filters.formatTime(log.start_time) }}
        <span style="margin-left: 16px"><b>已耗时:</b> {{ log.total_time > 0 ? log.total_time : 1 }} 秒</span>
        <span v-if="log.retry_times > 0" style="margin-left: 16px"><b>重试:</b> {{ log.retry_times }} 次</span>
      </div>
    </div>
    <div style="margin: 8px 0">
      <el-checkbox v-model="autoScroll" size="small">自动滚动到最新输出</el-checkbox>
      <el-button size="small" style="margin-left: 12px" @click="load">刷新</el-button>
      <el-button size="small" @click="copy" :disabled="!result">复制</el-button>
    </div>
    <pre ref="box" class="log">{{ shown }}</pre>
  </el-dialog>
</template>

<script>
import taskLogService from '../../api/taskLog'

export default {
  props: ['modelValue', 'logId'],
  emits: ['update:modelValue'],
  data () {
    return {
      log: null,
      autoScroll: true,
      timer: null
    }
  },
  computed: {
    visible: {
      get () { return this.modelValue },
      set (v) { this.$emit('update:modelValue', v) }
    },
    running () {
      return !!this.log && this.log.status === 1
    },
    result () {
      return this.log ? this.log.result : ''
    },
    shown () {
      if (!this.log) return '加载中…'
      if (this.result) return this.result
      return this.running ? '任务正在执行, 等待输出…(节点有新输出时会自动显示)' : '(没有输出)'
    }
  },
  watch: {
    modelValue (open) {
      if (open) {
        this.log = null
        this.autoScroll = true
        this.load()
      } else {
        this.stopTimer()
      }
    }
  },
  beforeUnmount () {
    this.stopTimer()
  },
  methods: {
    load () {
      const id = this.logId
      taskLogService.detail(id, (data) => {
        if (id !== this.logId || !this.visible) return
        this.log = data
        this.$nextTick(this.scrollToEnd)
        // 执行中: 每 1.5 秒拉取一次最新输出; 结束后自动停止
        if (data.status === 1) {
          this.startTimer()
        } else {
          this.stopTimer()
        }
      })
    },
    startTimer () {
      if (this.timer) return
      this.timer = setInterval(this.load, 1500)
    },
    stopTimer () {
      if (this.timer) {
        clearInterval(this.timer)
        this.timer = null
      }
    },
    scrollToEnd () {
      const box = this.$refs.box
      if (box && this.autoScroll) {
        box.scrollTop = box.scrollHeight
      }
    },
    copy () {
      navigator.clipboard.writeText(this.result).then(
        () => this.$message.success('已复制'),
        () => this.$message.error('复制失败')
      )
    }
  }
}
</script>

<style scoped>
.meta {
  font-size: 13px;
  line-height: 1.8;
  color: var(--el-text-color-regular);
  word-break: break-all;
}
.log {
  margin: 0;
  padding: 10px 12px;
  max-height: 55vh;
  min-height: 160px;
  overflow: auto;
  background: #1e1e1e;
  color: #d4d4d4;
  border-radius: 4px;
  font-family: Consolas, Menlo, monospace;
  font-size: 12.5px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
