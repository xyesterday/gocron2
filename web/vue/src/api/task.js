import httpClient from '../utils/httpClient'

export default {
  // 任务列表
  list (query, callback) {
    httpClient.batchGet([
      {
        uri: '/task',
        params: query
      },
      {
        uri: '/host/all'
      }
    ], callback)
  },

  dependencyList (query, callback) {
    httpClient.batchGet([
      {
        uri: '/task/dependency',
        params: query
      },
      {
        uri: '/host/all'
      }
    ], callback)
  },

  detail (id, callback) {
    httpClient.batchGet([
      {
        uri: `/task/${id}`
      },
      {
        uri: '/host/all'
      }
    ], callback)
  },

  update (data, callback, onFail) {
    httpClient.post('/task/store', data, callback, onFail)
  },

  remove (id, callback) {
    httpClient.post(`/task/remove/${id}`, {}, callback)
  },

  enable (id, callback) {
    httpClient.post(`/task/enable/${id}`, {}, callback)
  },

  disable (id, callback) {
    httpClient.post(`/task/disable/${id}`, {}, callback)
  },

  run (id, callback) {
    httpClient.get(`/task/run/${id}`, {}, callback)
  },

  // 导出任务(迁移用): ids 为空表示全部
  exportTasks (params, callback) {
    httpClient.get('/task/export', params, callback)
  },

  // 导入任务: dry_run=1 只预览, 不写入任何数据
  importTasks (data, callback) {
    httpClient.post('/task/import', data, callback)
  },

  tagList(callback){
    httpClient.get(`/task/tags`, {}, callback)
  }
}
