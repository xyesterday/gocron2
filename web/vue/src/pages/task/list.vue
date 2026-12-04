<script setup>
import appPage from '../../layout/page.vue'
import taskLogPanel from '../../components/taskLogPanel.vue'
import taskResult from '../../components/taskResult.vue'
import dialogLogResult from '../../components/dialog/logResult.vue'
import taskExportDialog from '../../components/taskExportDialog.vue'
import taskImportDialog from '../../components/taskImportDialog.vue'
</script>
<template>
  <appPage>
    <el-form :inline="true">
      <el-row>
        <el-form-item>
          <el-input placeholder="请输入任务ID" v-model.trim="searchParams.id"></el-input>
        </el-form-item>
        <el-form-item>
          <el-input placeholder="请输入任务名称" v-model.trim="searchParams.name"></el-input>
        </el-form-item>
        <el-form-item>
          <el-input placeholder="请输入任务命令" v-model.trim="searchParams.command"></el-input>
        </el-form-item>
        <el-form-item>
          <el-input placeholder="请输入标签" v-model.trim="searchParams.tag"></el-input>
        </el-form-item>
        <el-form-item>
          <el-select v-model.trim="searchParams.protocol" placeholder="请选择执行方式" clearable>
            <el-option
              v-for="item in protocolList"
              :key="item.value"
              :label="item.label"
              :value="item.value">
            </el-option>
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-select v-model.trim="searchParams.host_id" placeholder="请选择任务节点" clearable>
            <el-option
              v-for="item in hosts"
              :key="item.id"
              :label="item.alias + ' - ' + item.name + ':' + item.port"
              :value="item.id">
            </el-option>
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-select v-model.trim="searchParams.status" placeholder="请选择状态" clearable>
            <el-option
              v-for="item in statusList"
              :key="item.value"
              :label="item.label"
              :value="item.value">
            </el-option>
          </el-select>
        </el-form-item>
      </el-row>
      <el-row>
        <el-button type="primary" icon="Search" @click="search()">搜索</el-button>
        <el-button type="info" icon="CircleClose" @click="resetSearch()">重置</el-button>
      </el-row>
    </el-form>
    <el-row type="flex" justify="end">
      <el-button icon="Download" @click="exportDialog = true" v-if="isAdmin">导出{{ selectedTasks.length ? '(已选 ' + selectedTasks.length + ')' : '' }}</el-button>
      <el-button icon="Upload" @click="importDialog = true" v-if="isAdmin">导入</el-button>
      <el-button type="primary" icon="Edit" @click="toEdit(null)" v-if="$store.getters.user.isAdmin">新增</el-button>
      <el-button type="info" icon="Refresh" @click="refresh">刷新</el-button>
    </el-row>
    <el-container>
      <el-table :data="tasks" border row-key="id" @selection-change="onSelect">
        <el-table-column type="selection" width="40" reserve-selection v-if="isAdmin" />
        <el-table-column type="expand">
          <template #default="scope">
            <el-descriptions border>
              <el-descriptions-item>
                <template #label>任务创建时间</template>
                {{$filters.formatTime(scope.row.created)}}
              </el-descriptions-item>
              <el-descriptions-item>
                <template #label>任务类型</template>
                {{formatLevel(scope.row.level)}}
              </el-descriptions-item>
              <el-descriptions-item>
                <template #label>单实例运行</template>
                {{formatMulti(scope.row.multi)}}
              </el-descriptions-item>
              <el-descriptions-item>
                <template #label>超时时间</template>
                {{formatTimeout(scope.row.timeout)}}
              </el-descriptions-item>
              <el-descriptions-item>
                <template #label>重试次数</template>
                {{scope.row.retry_times}}
              </el-descriptions-item>
              <el-descriptions-item>
                <template #label>重试间隔</template>
                {{formatRetryTimesInterval(scope.row.retry_interval)}}
              </el-descriptions-item>
              <el-descriptions-item>
                <template #label>任务节点</template>
                <el-tag v-for="item in scope.row.hosts" :key="item.host_id">
                  {{item.alias}} - {{item.name}}:{{item.port}}
                </el-tag>
              </el-descriptions-item>
              <el-descriptions-item>
                <template #label>命令</template>
                <el-input
                  v-model="scope.row.command"
                  type="textarea"
                  disabled
                  autosize
                />
              </el-descriptions-item>
              <el-descriptions-item>
                <template #label>备注</template>
                <el-input
                  v-model="scope.row.remark"
                  type="textarea"
                  disabled
                  autosize
                />
              </el-descriptions-item>
            </el-descriptions>
          </template>
        </el-table-column>
        <el-table-column
          prop="id"
          label="ID" width="56" align="center">
        </el-table-column>
        <el-table-column
          prop="name"
          label="任务名称" min-width="140" show-overflow-tooltip>
        </el-table-column>
        <el-table-column
          prop="tag"
          label="标签" width="90">
          <template #default="scope">
            <el-button size="small" type="success" plain @click="toTasksByTag(scope.row)" v-if="scope.row.tag">{{scope.row.tag}}</el-button>
          </template>
        </el-table-column>
        <el-table-column
          prop="spec"
          label="cron表达式"
          width="125">
          <template #default="scope">
            <span class="mono">{{scope.row.spec}}</span>
          </template>
        </el-table-column>
        <el-table-column label="最后执行时间" width="150">
          <template #default="scope">
            <span v-if="scope.row.last_run_info && scope.row.last_run_info.id">
              {{$filters.formatTime(scope.row.last_run_info.start_time)}}
            </span>
            <span v-else class="muted">从未执行</span>
          </template>
        </el-table-column>
        <el-table-column label="最后结果" width="92" align="center">
          <template #default="scope">
            <!-- 点击状态标签可以直接查看(执行中则是实时)日志 -->
            <span v-if="scope.row.last_run_info && scope.row.last_run_info.id"
              class="clickable" @click="showResult(scope.row.last_run_info)">
              <taskResult :modelValue="scope.row.last_run_info.status"></taskResult>
            </span>
            <span v-else class="muted">-</span>
          </template>
        </el-table-column>
        <el-table-column label="下次执行时间" width="150">
          <template #default="scope">
            {{$filters.formatTime(scope.row.next_run_time)}}
          </template>
        </el-table-column>
        <el-table-column
          prop="protocol"
          :formatter="formatProtocol"
          label="方式" width="64" align="center">
        </el-table-column>
        <el-table-column
          label="状态" width="64" align="center" v-if="isAdmin" >
            <template #default="scope">
              <el-switch
                v-if="scope.row.level === 1"
                v-model="scope.row.status"
                :active-value="1"
                :inactive-value="0"
                @change="changeStatus(scope.row)"
                :disabled="!checkAuth(scope.row)">
              </el-switch>
            </template>
        </el-table-column>
        <el-table-column label="状态" width="64" align="center" v-else>
          <template #default="scope">
            <el-switch
              v-if="scope.row.level === 1"
              v-model="scope.row.status"
              :active-value="1"
              :inactive-value="0"
              disabled>
            </el-switch>
          </template>
        </el-table-column>
        <el-table-column
          align="center"
          header-align="left"
          label="操作"
          fixed="right"
          :width="isAdmin ? 296 : 96">
          <template #default="scope">
            <!-- 顺序: 查看日志 → 手动执行 → 编辑 → 删除(删除会二次确认) -->
            <el-button-group class="ops">
              <el-button type="info" size="small" @click="showLog(scope.row)">查看日志</el-button>
              <el-button type="success" size="small" v-if="isAdmin" @click="runTask(scope.row)" :disabled="!checkAuth(scope.row)">手动执行</el-button>
              <el-button type="primary" size="small" v-if="isAdmin" @click="toEdit(scope.row)" :disabled="!checkAuth(scope.row)">编辑</el-button>
              <el-button type="warning" size="small" v-if="isAdmin" @click="cloneTask(scope.row)">克隆</el-button>
              <el-button type="danger" size="small" v-if="isAdmin" @click="remove(scope.row)" :disabled="!checkAuth(scope.row)">删除</el-button>
            </el-button-group>
          </template>
        </el-table-column>
      </el-table>
    </el-container>
    <el-row type="flex" justify="end">
      <el-pagination
        background
        layout="prev, pager, next, sizes, total"
        :total="taskTotal"
        :current-page="searchParams.page"
        :page-size="searchParams.page_size"
        @size-change="changePageSize"
        @current-change="changePage"
        @prev-click="changePage"
        @next-click="changePage">
      </el-pagination>
    </el-row>
    <el-dialog v-model="logDialog" :title="'任务日志 - ' + logTask.name + ' (ID ' + logTask.id + ')'"
      width="1000px" top="5vh" destroy-on-close>
      <taskLogPanel v-if="logDialog" :taskId="logTask.id" />
    </el-dialog>
    <dialogLogResult v-model="resultDialog" :logId="resultLogId"></dialogLogResult>
    <taskExportDialog v-model="exportDialog" :selectedIds="selectedTasks.map(t => t.id)" />
    <taskImportDialog v-model="importDialog" @done="refreshAfterImport" />
  </appPage>
</template>

<script>
import taskService from '../../api/task'

export default {
  data () {
    return {
      tasks: [],
      hosts: [],
      tagList: [],
      taskTotal: 0,
      searchParams: {
        page_size: 20,
        page: 1,
        id: sessionStorage.getItem('searchParams.id') || '',
        protocol: sessionStorage.getItem('searchParams.protocol') || '',
        name: sessionStorage.getItem('searchParams.name') || '',
        tag: sessionStorage.getItem('searchParams.tag') || '',
        host_id: Number(sessionStorage.getItem('searchParams.host_id')) || '',
        status: sessionStorage.getItem('searchParams.status') || '',
        command: sessionStorage.getItem('searchParams.command') || '',
      },
      isAdmin: this.$store.getters.user.isAdmin,
      logDialog: false,
      resultDialog: false,
      exportDialog: false,
      importDialog: false,
      selectedTasks: [],
      resultLogId: 0,
      timer: null,
      logTask: { id: 0, name: "" },
      protocolList: [
        {
          value: '1',
          label: 'http'
        },
        {
          value: '2',
          label: 'shell'
        }
      ],
      statusList: [
        {
          value: '2',
          label: '激活'
        },
        {
          value: '1',
          label: '停止'
        }
      ]
    }
  },
  created () {
    const hostId = this.$route.query.host_id
    if (hostId) {
      this.searchParams.host_id = hostId
    }
    this.initTagList()
    this.search()
    // 有任务正在执行时, 每 5 秒静默刷新一次列表, "最后结果"会自动从"执行中"变成"成功/失败"
    this.timer = setInterval(this.silentRefresh, 5000)
  },
  beforeUnmount () {
    clearInterval(this.timer)
  },
  methods: {
    changeStatus (item) {
      if (item.status) {
        taskService.enable(item.id)
      } else {
        taskService.disable(item.id)
      }
    },
    formatProtocol (row, col) {
      if (row[col.property] === 2) {
        return 'shell'
      }
      if (row.http_method === 1) {
        return 'http-get'
      }
      return 'http-post'
    },
    formatLevel (value) {
      if (value === 1) {
        return '主任务'
      }
      return '子任务'
    },
    formatTimeout (value) {
      if (value > 0) {
        return value + '秒'
      }
      return '不限制'
    },
    formatRetryTimesInterval (value) {
      if (value > 0) {
        return value + '秒'
      }
      return '系统默认'
    },
    formatMulti (value) {
      if (value > 0) {
        return '否'
      }
      return '是'
    },
    changePage (page) {
      this.searchParams.page = page
      this.search()
    },
    changePageSize (pageSize) {
      this.searchParams.page_size = pageSize
      this.search()
    },
    resetSearch () {
      this.searchParams = this.$options.data.call(this).searchParams
      this.search()
    },
    search (callback = null) {
      this.tasks = []
      this.hosts = []
      taskService.list(this.searchParams, (tasks, hosts) => {
        this.tasks = tasks.data
        this.taskTotal = tasks.total
        this.hosts = hosts
        if (callback) {
          callback()
        }
      })
    },
    // 静默刷新: 不清空列表, 不弹提示, 只在有任务处于"执行中"时才请求
    silentRefresh (force = false) {
      if (!force && !this.tasks.some(t => t.last_run_info && t.last_run_info.status === 1)) {
        return
      }
      taskService.list(this.searchParams, (tasks) => {
        this.tasks = tasks.data
        this.taskTotal = tasks.total
      })
    },
    initTagList(){
      taskService.tagList((list) => {
        this.tagList = list
      })
    },
    runTask (item) {
      this.$appConfirm(() => {
        taskService.run(item.id, () => {
          this.$message.success('任务已开始执行')
          setTimeout(() => this.silentRefresh(true), 1500)
        })
      }, true)
    },
    remove (item) {
      this.$appConfirm(() => {
        taskService.remove(item.id, () => {
          this.refresh()
        })
      })
    },
    onSelect (rows) {
      this.selectedTasks = rows
    },
    refreshAfterImport () {
      this.search()
      this.initTagList()
    },
    // 克隆: 打开新建页面, 并带上原任务的全部配置, 修改后保存即可快速创建相似的任务
    cloneTask (item) {
      this.$router.push({ path: '/task/create', query: { clone: item.id } })
    },
    // 点击"最后结果"直接查看那次执行的结果(执行中则是实时日志)
    showResult (lastRun) {
      this.resultLogId = lastRun.id
      this.resultDialog = true
    },
    // 在弹窗里查看该任务的日志(无需跳转页面)
    showLog (item) {
      this.logTask = { id: item.id, name: item.name }
      this.logDialog = true
    },
    refresh () {
      this.search(() => {
        this.$message.success('刷新成功')
      })
    },
    checkAuth (item) {
      return item.creator === 0 || this.$store.getters.user.isSuperAdmin || item.creator === parseInt(this.$store.getters.user.uid)
    },
    toEdit (item) {
      let path = ''
      if (item === null) {
        path = '/task/create'
      } else {
        path = `/task/edit/${item.id}`
      }
      this.$router.push(path)
    },
    toTasksByTag (item) {
      this.searchParams.tag = item.tag
      this.search()
    }
  }
}
</script>

<style scoped>
.mono {
  font-family: Consolas, Menlo, monospace;
  font-size: 12.5px;
}
.muted {
  color: var(--el-text-color-placeholder);
}
.clickable {
  cursor: pointer;
}
/* 四个按钮保持在同一行, 不换行 */
.ops {
  display: inline-flex;
  flex-wrap: nowrap;
  white-space: nowrap;
}
</style>
