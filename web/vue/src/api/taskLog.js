import httpClient from '../utils/httpClient'

export default {
  list (query, callback) {
    httpClient.get('/task/log', query, callback)
  },

  // 单条日志详情(含完整执行结果), 任务执行中时可以反复调用来实时查看输出
  detail (id, callback) {
    httpClient.get(`/task/log/detail/${id}`, {}, callback)
  },

  clear (callback) {
    httpClient.post('/task/log/clear', {}, callback)
  },

  stop (id, taskId, callback) {
    httpClient.post('/task/log/stop', {id, task_id: taskId}, callback)
  },

  remove(month,callback){
    httpClient.post(`/task/log/remove/${month}`,{},callback)
  },

  removeDay(day,callback){
    httpClient.post(`/task/log/remove/day/${day}`,{},callback)
  }
}
