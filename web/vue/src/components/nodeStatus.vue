<template>
  <el-tooltip placement="bottom" effect="light" :show-after="150">
    <template #content>
      <div class="tip">
        <div class="tip-title">任务节点 <span v-if="nodes.length">{{ online }}/{{ nodes.length }} 在线</span></div>
        <div v-if="failed" class="off">无法获取节点状态</div>
        <div v-else-if="!nodes.length" class="muted">还没有添加任务节点, 点击前往添加</div>
        <div v-for="n in shownNodes" :key="n.id" class="row">
          <span :class="['dot-mini', n.online ? 'on' : 'off']"></span>
          <span class="name">{{ n.alias }} - {{ n.name }}:{{ n.port }}</span>
          <span v-if="n.online" class="muted">{{ n.latency_ms }}ms</span>
          <span v-else class="off">{{ n.error || '离线' }}</span>
        </div>
        <div v-if="nodes.length > shownNodes.length" class="muted">… 还有 {{ nodes.length - shownNodes.length }} 个</div>
      </div>
    </template>
    <!-- 麻将"筒子"式的点阵: N 个节点显示 N 个点(最多 9 个, 最多 3 行), 离线的节点显示为红色 -->
    <div :class="['dots', { alert: offline > 0 }]" aria-label="节点在线状态">
      <span v-for="cell in cells" :key="cell.pos" class="cell"
        :style="{ gridRow: cell.row + 1, gridColumn: cell.col + 1 }">
        <i :class="['dot', cell.kind]"></i>
      </span>
    </div>
  </el-tooltip>
</template>

<script>
import hostService from '../api/host'

// 3x3 点阵中各数量对应的位置 [行, 列], 参照麻将筒子的排布
const LAYOUTS = {
  1: [[1, 1]],
  2: [[0, 1], [2, 1]],
  3: [[0, 0], [1, 1], [2, 2]],
  4: [[0, 0], [0, 2], [2, 0], [2, 2]],
  5: [[0, 0], [0, 2], [1, 1], [2, 0], [2, 2]],
  6: [[0, 0], [0, 2], [1, 0], [1, 2], [2, 0], [2, 2]],
  7: [[0, 0], [0, 2], [1, 0], [1, 1], [1, 2], [2, 0], [2, 2]],
  8: [[0, 0], [0, 1], [0, 2], [1, 0], [1, 2], [2, 0], [2, 1], [2, 2]],
  9: [[0, 0], [0, 1], [0, 2], [1, 0], [1, 1], [1, 2], [2, 0], [2, 1], [2, 2]]
}
const POLL_MS = 30000
const MAX_TIP_ROWS = 20

export default {
  data () {
    return { nodes: [], failed: false, loaded: false, timer: null }
  },
  computed: {
    online () { return this.nodes.filter(n => n.online).length },
    offline () { return this.nodes.length - this.online },
    shownNodes () {
      // 离线的排在前面, 提示框里最多显示 MAX_TIP_ROWS 行
      return [...this.nodes].sort((a, b) => a.online - b.online).slice(0, MAX_TIP_ROWS)
    },
    cells () {
      const total = this.nodes.length
      if (this.failed || !this.loaded || total === 0) {
        // 没有节点 / 状态未知: 一个灰色空心点
        return [{ pos: 0, row: 1, col: 1, kind: 'unknown' }]
      }
      // 超过 9 个节点时只显示 9 个点; 只要有节点离线, 至少有 1 个红点, 其余按比例
      const n = Math.min(total, 9)
      let red = this.offline
      if (total > 9) {
        red = this.offline === 0 ? 0 : Math.max(1, Math.round(this.offline * 9 / total))
      }
      red = Math.min(red, n)
      return LAYOUTS[n].map(([row, col], i) => ({
        pos: i, row, col, kind: i >= n - red ? 'off' : 'on'
      }))
    }
  },
  watch: {
    // 切换页面时顺便刷新(例如刚在节点页增删了节点); 后端有短缓存, 不会造成额外压力
    '$route.path' () {
      this.load()
    }
  },
  mounted () {
    this.load()
    this.timer = setInterval(this.load, POLL_MS)
    document.addEventListener('visibilitychange', this.onVisible)
  },
  beforeUnmount () {
    clearInterval(this.timer)
    document.removeEventListener('visibilitychange', this.onVisible)
  },
  methods: {
    onVisible () {
      // 页面切回前台时马上刷新一次
      if (!document.hidden) this.load()
    },
    load () {
      if (document.hidden) return // 后台标签页不轮询
      hostService.status((list) => {
        this.nodes = list || []
        this.failed = false
        this.loaded = true
      })
      // 请求失败时 httpClient 会弹出统一的错误提示; 这里用超时标记"状态未知"
      const mark = this.nodes
      setTimeout(() => {
        if (!this.loaded && mark === this.nodes) this.failed = true
      }, 6000)
    }
  }
}
</script>

<style scoped>
.dots {
  display: grid;
  grid-template-columns: repeat(3, 8px);
  grid-template-rows: repeat(3, 8px);
  gap: 3px;
  padding: 4px;
  border-radius: 6px;
  cursor: pointer;
}
.dots.alert {
  background: rgba(245, 108, 108, 0.12);
}
.cell {
  display: flex;
  align-items: center;
  justify-content: center;
}
.dot {
  display: block;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  box-sizing: border-box;
}
.dot.on {
  background: #67c23a;
}
.dot.off {
  background: #f56c6c;
  animation: pulse 1.6s ease-in-out infinite;
}
.dot.unknown {
  border: 2px solid var(--el-text-color-placeholder);
}
@keyframes pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.45; }
}
.tip {
  min-width: 220px;
  font-size: 12px;
  line-height: 1.9;
}
.tip-title {
  font-weight: bold;
  margin-bottom: 2px;
}
.row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.row .name {
  flex: 1;
  white-space: nowrap;
}
.dot-mini {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  display: inline-block;
}
.dot-mini.on { background: #67c23a; }
.dot-mini.off { background: #f56c6c; }
.muted { color: var(--el-text-color-secondary); }
.off { color: #f56c6c; }
</style>
