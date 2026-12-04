<script setup>
import taskResult from './taskResult.vue'
import dialogLogResult from './dialog/logResult.vue'
</script>
<template>
  <div>
    <el-form :inline="true" size="small">
      <el-form-item>
        <el-select v-model="searchParams.status" placeholder="全部状态" clearable style="width: 130px" @change="changeFilter">
          <el-option v-for="item in statusList" :key="item.value" :label="item.label" :value="item.value"></el-option>
        </el-select>
      </el-form-item>
      <el-form-item>
        <el-button type="info" @click="refresh">刷新</el-button>
        <el-button type="success" v-if="isAdmin" @click="runTask">手动执行</el-button>
      </el-form-item>
      <el-form-item v-if="runningCount > 0">
        <el-tag type="primary" effect="plain">
          <el-icon class="is-loading" style="vertical-align: middle"><Loading /></el-icon>
          {{ runningCount }} 个正在执行, 列表每 3 秒自动刷新
        </el-tag>
      </el-form-item>
    </el-form>

    <el-table :data="logs" border size="small" v-loading="loading" max-height="55vh">
      <el-table-column prop="id" label="日志ID" width="80"></el-table-column>
      <el-table-column label="执行方式" width="80">
        <template #default="scope">{{ scope.row.protocol === 1 ? 'http' : 'shell' }}</template>
      </el-table-column>
      <el-table-column prop="hostname" label="任务节点" min-width="120"></el-table-column>
      <el-table-column label="时间" width="230">
        <template #default="scope">
          开始: {{ $filters.formatTime(scope.row.start_time) }}<br>
          <span v-if="scope.row.status !== 1">结束: {{ $filters.formatTime(scope.row.end_time) }}<br></span>
          耗时: {{ scope.row.total_time > 0 ? scope.row.total_time : 1 }} 秒<span v-if="scope.row.retry_times > 0">, 重试 {{ scope.row.retry_times }} 次</span>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="90" align="center">
        <template #default="scope">
          <taskResult :modelValue="scope.row.status"></taskResult>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="170" align="center">
        <template #default="scope">
          <el-button size="small" :type="scope.row.status === 1 ? 'primary' : scope.row.status === 0 ? 'warning' : 'success'"
            v-if="scope.row.status !== 3" @click="showResult(scope.row)">
            {{ scope.row.status === 1 ? '实时日志' : '查看结果' }}
          </el-button>
          <el-button size="small" type="danger"
            v-if="isAdmin && scope.row.status === 1 && scope.row.protocol === 2"
            @click="stopTask(scope.row)">停止</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-row type="flex" justify="end" style="margin-top: 10px">
      <el-pagination
        background
        size="small"
        layout="prev, pager, next, sizes, total"
        :page-sizes="[10, 20, 50]"
        :total="total"
        :current-page="searchParams.page"
        :page-size="searchParams.page_size"
        @size-change="changePageSize"
        @current-change="changePage">
      </el-pagination>
    </el-row>

    <dialogLogResult v-model="resultVisible" :logId="currentLogId"></dialogLogResult>
  </div>
</template>

<script>
import taskLogService from '../api/taskLog'
import taskService from '../api/task'

export default {
  props: {
    taskId: { type: [Number, String], required: true }
  },
  data () {
    return {
      logs: [],
      total: 0,
      loading: false,
      timer: null,
      searchParams: {
        task_id: this.taskId,
        page: 1,
        page_size: 10,
        status: ''
      },
      isAdmin: this.$store.getters.user.isAdmin,
      resultVisible: false,
      currentLogId: 0,
      statusList: [
        { value: '1', label: '失败' },
        { value: '2', label: '执行中' },
        { value: '3', label: '成功' },
        { value: '4', label: '取消' }
      ]
    }
  },
  computed: {
    runningCount () {
      return this.logs.filter(l => l.status === 1).length
    }
  },
  created () {
    this.search()
    // 弹窗开着时每 3 秒静默刷新一次列表(不闪烁), 这样新触发的任务和状态变化都能及时看到
    this.timer = setInterval(() => this.search(null, true), 3000)
  },
  beforeUnmount () {
    clearInterval(this.timer)
  },
  methods: {
    search (callback = null, silent = false) {
      if (!silent) this.loading = true
      taskLogService.list(this.searchParams, (data) => {
        this.logs = data.data
        this.total = data.total
        this.loading = false
        if (callback) callback()
      })
    },
    changeFilter () {
      this.searchParams.page = 1
      this.search()
    },
    changePage (page) {
      this.searchParams.page = page
      this.search()
    },
    changePageSize (size) {
      this.searchParams.page_size = size
      this.searchParams.page = 1
      this.search()
    },
    refresh () {
      this.search(() => this.$message.success('刷新成功'))
    },
    showResult (row) {
      this.currentLogId = row.id
      this.resultVisible = true
    },
    stopTask (row) {
      taskLogService.stop(row.id, row.task_id, () => {
        this.search()
      })
    },
    runTask () {
      this.$appConfirm(() => {
        taskService.run(this.taskId, () => {
          this.$message.success('任务已开始执行')
          this.searchParams.page = 1
          setTimeout(() => this.search(), 500)
        })
      }, true)
    }
  }
}
</script>
