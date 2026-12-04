import httpClient from '../utils/httpClient'

export default {
  // 任务列表
  list (query, callback) {
    httpClient.get('/host', query, callback)
  },

  all (query, callback) {
    httpClient.get('/host/all', {}, callback)
  },

  detail (id, callback) {
    httpClient.get(`/host/${id}`, {}, callback)
  },

  update (data, callback) {
    httpClient.post('/host/store', data, callback)
  },

  remove (id, callback) {
    httpClient.post(`/host/remove/${id}`, {}, callback)
  },

  // 所有节点的在线状态(轻量检测, 不会在节点上执行命令)
  status (callback) {
    httpClient.get('/host/status', {}, callback)
  },

  ping (id, callback) {
    httpClient.get(`/host/ping/${id}`, {}, callback)
  }
}
