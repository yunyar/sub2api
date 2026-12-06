export default {
  nav: {
    upstreamBilling: '上游扣费核对'
  },
  adminUpstreamBilling: {
    title: '上游扣费核对',
    views: { accounts: '账号日账', anomalies: '异常请求' },
    loadFailed: '加载失败，请刷新后重试。',
    description: '核对上游供应商实际扣了我们多少钱、该不该扣；用户请求失败时我们已自动免扣，上游若照收可凭明细申诉。',
    range: {
      d7: '近 7 天',
      d30: '近 30 天'
    },
    runNow: '立即核对',
    running: '核对中…',
    lastChecked: '最近核对：{time}',
    neverChecked: '尚未核对',
    runDone: '已核对 {count} 个上游账号',
    stats: {
      closedDays: '仅统计已结束日期',
      waived: '已为用户免扣',
      waivedHint: '依据已记录的免扣金额',
      attention: '需要关注的上游',
      attentionHint: '共 {total} 个上游账号',
      paused: '自动暂停中',
      pausedHint: '失败过多已停止调度，恢复后自动放行'
    },
    accounts: {
      title: '上游账号',
      subtitle: '按天比对上游账单与我方记录',
      empty: '还没有可核对的上游账号',
      emptyHint: '只有接入的上游也是 sub2api（「上游计费探测」显示正常）时才能自动核对。点「立即核对」试试。',
      balance: '上游余额',
      charged: '上游实扣',
      shouldPay: '本地估算',
      diff: '估算差额',
      requests: '请求数',
      upstream: '上游',
      ours: '我方',
      rate: '计费倍率',
      actual: '实际',
      agreed: '约定',
      unknown: '未知',
      days: '每日情况',
      showDetail: '查看每日明细',
      hideDetail: '收起明细',
      recheck: '重新核对',
      date: '日期',
      conclusion: '结论',
      waivedNote: '其中 {count} 笔已记录客户免扣'
    },
    verdict: {
      ok: '未发现明显差异',
      mismatch: '有差异待核对',
      rate: '倍率不符',
      partial: '今日统计中',
      noLocal: '我方无记录',
      noData: '暂无数据'
    },
    anomalies: {
      title: '异常请求明细',
      subtitle: '这些请求失败了，我们没向用户收费；上游可能已经扣了我们的钱',
      empty: '没有异常请求',
      emptyHint: '当前筛选条件下没有需要处理的请求。',
      allAccounts: '全部上游账号',
      time: '时间',
      account: '上游账号',
      what: '发生了什么',
      usage: '上游计量',
      upstreamCost: '上游可能扣',
      waived: '已为用户免扣',
      status: '处理状态',
      copy: '复制请求号',
      copied: '已复制',
      requestId: '请求号',
      upstreamRequestId: '上游请求号',
      selected: '已选 {count} 条',
      selectAll: '选择本页全部记录',
      selectRow: '选择记录 {id}',
      clear: '取消选择',
      exportCsv: '导出本页 CSV',
      updated: '已更新 {count} 条',
      prev: '上一页',
      next: '下一页',
      page: '第 {page} / {pages} 页，共 {total} 条'
    },
    filter: {
      open: '待处理',
      disputed: '已申诉',
      resolved: '已解决',
      ignored: '已忽略',
      all: '全部'
    },
    action: {
      disputed: '标记为已申诉',
      resolved: '标记为已解决',
      ignored: '忽略',
      open: '重新打开'
    },
    kind: {
      waived_upstream_incomplete: '上游中途断开，用户没收到完整回复',
      waived_client_gone: '用户等不及先断开了，还没收到任何内容',
      waived_unverified_usage: '客户中途断开，输出量无法核实，已免扣',
      upstream_error_event: '上游返回错误（如余额不足），请求失败'
    },
    usage: {
      cacheWrite: '缓存写 {n}',
      output: '输出 {n}',
      input: '输入 {n}',
      none: '—'
    },
    paused: {
      title: '自动暂停中的账号',
      since: '{time} 暂停',
      nextProbe: '下次探测 {time}',
      attempts: '已探测 {count} 次',
      noAvailable: '上游无可用账号',
      quota: '上游额度 / 余额不足'
    },
    help: {
      title: '这些数字怎么来的？',
      line1: '「上游实扣」来自上游 sub2api 的 /v1/usage 日账单；「按我方记录应扣」= 我方记录的标准成本 × 约定倍率。',
      line2: '上游实扣明显高于应扣、请求数比我方多、或实际倍率高于约定倍率时，会标记为异常。当天数据仍在累计，次日才下结论。',
      line3: '用户请求失败（上游中途断开、用户收到内容前就断开、上游报错）时我们不向用户收费，并把这些请求记入明细，方便导出给上游申诉。'
    }
  }
}
