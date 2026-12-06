export default {
  nav: {
    upstreamBilling: '上游扣费核对'
  },
  adminUpstreamBilling: {
    title: '上游扣费核对',
    description: '查看上游可能异常计费的请求，并按天与上游账单对账；下游已对这些请求免扣。',
    tabs: {
      reconcile: '每日对账',
      anomalies: '异常台账',
      autoPause: '自动暂停中的账号'
    },
    filters: {
      account: '账号 ID',
      startDate: '开始日期',
      endDate: '结束日期',
      status: '状态',
      kind: '类型',
      all: '全部',
      onlyIssue: '只看异常',
      search: '查询'
    },
    actions: {
      runAll: '立即对账全部账号',
      runOne: '对账该账号',
      markDisputed: '标记已申诉',
      markResolved: '标记已解决',
      markIgnored: '忽略',
      reopen: '重新打开',
      exportCsv: '导出 CSV'
    },
    reconcile: {
      date: '日期',
      account: '账号',
      upstreamRequests: '上游请求数',
      localRequests: '本地请求数',
      upstreamCost: '上游标准成本',
      localCost: '本地标准成本',
      upstreamActual: '上游实扣',
      rate: '实际 / 约定倍率',
      waived: '本地免扣',
      overcharge: '可申诉金额(估)',
      balance: '上游余额',
      status: '状态',
      message: '说明',
      empty: '暂无对账数据。只有「上游计费探测」成功的 sub2api 兼容上游账号才会参与对账。',
      runDone: '已完成 {count} 个账号的对账'
    },
    anomalies: {
      time: '时间',
      account: '账号',
      request: '请求号 / 上游请求号',
      model: '模型',
      kind: '类型',
      tokens: 'Token（输入 / 输出 / 缓存写 / 缓存读）',
      estCost: '上游成本(估)',
      waived: '下游免扣',
      status: '状态',
      detail: '详情',
      summaryTitle: '按账号汇总',
      requests: '请求数',
      empty: '暂无异常记录',
      updated: '已更新 {count} 条',
      selectFirst: '请先勾选记录'
    },
    kind: {
      waived_upstream_incomplete: '上游流不完整（下游免扣）',
      waived_client_gone: '客户端收到内容前断开（下游免扣）',
      upstream_error_event: '上游流内错误事件'
    },
    status: {
      open: '待处理',
      disputed: '已申诉',
      resolved: '已解决',
      ignored: '已忽略',
      ok: '一致',
      mismatch: '上游多计费',
      rate_mismatch: '倍率不符',
      in_progress: '当日累计中',
      no_local_usage: '本地无记录'
    },
    autoPause: {
      account: '账号 ID',
      kind: '暂停原因',
      pausedAt: '暂停时间',
      nextProbe: '下次探测',
      attempts: '已探测次数',
      empty: '当前没有被自动暂停的账号',
      kindNoAvailable: '上游无可用账号',
      kindQuota: '上游额度 / 余额受限'
    }
  }
}
