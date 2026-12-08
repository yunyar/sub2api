export default {
  nav: {
    upstreamBilling: '上游扣费核对'
  },
  adminUpstreamBilling: {
    title: '上游扣费核对',
    timing: { title: '断流结算凭证 v{v}', start: '网关接入', first: '首次写出有效内容', last: '最后写出有效内容', observed: '网关检测到断开', firstWait: '首段等待 / 上限', maxGap: '最长停顿 / 上限' },
    proof: {
      title: '核对凭证', identifiers: '请求信息', settlement: '本站结算', metering: '用量记录',
      pricing: '使用记录 #{id} · 倍率及减免前费用', multiplier: '本站计费倍率',
      search: '本站或上游请求号', delivered: '网关已确认写出的输出 Token',
      source: '用量来自网关计量记录，实扣来自匹配的本站使用记录。缺少记录显示为「—」。网关写出量与客户实际接收量需分别核对。',
      selectMatching: '选择全部 {count} 条匹配记录'
    },
    site: {
      gross: '本站减免前应计（用户侧）', waived: '本站已减免（用户侧）', charged: '本站实际计费（用户侧）',
      input: '输入 Token', output: '计量输出 Token', cacheRead: '缓存读取', cacheWrite: '缓存写入',
      detail: '异常详情'
    },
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
      overcharge: '上游多扣',
      overchargeHint: '有差异的日期里，上游实扣超出我方记录应扣的部分（已结束日期）',
      waived: '免扣请求的上游成本',
      waivedHint: '{count} 笔，上游已收、已计入应扣，没有向用户收取',
      cut: '已发出未拿到用量',
      cutHint: '已结束日期里发往上游、没拿到用量就结束的请求，上游可能已计费',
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
      shouldPay: '按我方记录应扣',
      overcharge: '上游多扣',
      waived: '免扣请求（上游已收）',
      requestCount: '{count} 笔',
      merged: '{count} 个账号共用同一上游 key，已合并对账',
      basis: '金额均为上游计费口径：上游实扣来自上游账单；应扣 = 我方用量记录 × 上游倍率；多扣 = 两者之差。',
      extraNote: '上游比我方多记了 {count} 次请求（我方没有用量记录）。同期我方有 {cut} 次请求已发往上游、没拿到用量就结束，可在「异常请求」中导出核对。',
      requests: '请求数',
      upstream: '上游',
      ours: '我方',
      days: '每日情况',
      showDetail: '查看每日明细',
      hideDetail: '收起明细',
      recheck: '重新核对',
      date: '日期',
      conclusion: '结论'
    },
    verdict: {
      ok: '未发现明显差异',
      mismatch: '上游多扣待核对',
      partial: '今日统计中',
      noLocal: '我方无记录',
      noData: '暂无数据'
    },
    anomalies: {
      title: '异常请求明细',
      subtitle: '这些请求失败了，我们没向用户收费；上游可能已经扣了我们的钱',
      empty: '没有异常请求',
      emptyHint: '当前筛选条件下没有异常记录。',
      allAccounts: '全部上游账号',
      allKinds: '全部异常类型',
      time: '时间',
      account: '上游账号',
      userId: '客户 ID',
      filterUser: '筛选',
      what: '发生了什么',
      usage: '上游计量',
      upstreamCost: '上游成本（上游口径）',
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
      exportCsv: '导出 CSV',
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
    handling: {
      title: '处理',
      batch: '批量处理',
      selectStatus: '选择处理状态',
      note: '处理备注',
      effect: '保存仅更新对账状态和备注，不会调整客户余额或自动提交申诉。'
    },
    share: {
      title: '客户截图预览',
      heading: '客户对账明细',
      count: '本次预览 {count} 条',
      fields: { time: '时间', model: '模型', reason: '情况', waived: '免扣金额', requestId: '本站请求号', charged: '本站实际计费', delivered: '网关确认写出 Token' },
      reasons: {
        disconnect_timing_exceeded: '等待达到约定时限，本次全免',
        disconnect_timing_review: '断开证据待核，本次暂免',
        disconnect_timing_input_only: '时限内断开，仅计已核实的输入和缓存',
        disconnect_timing_verified: '时限内断开，按已核实用量结算',
        waived_upstream_incomplete: '回复中途结束',
        waived_client_gone: '收到回复前断开',
        waived_unverified_usage: '回复途中断开，输出量无法核实',
        waived_verified_usage: '回复途中断开',
        upstream_error_event: '请求失败',
        cut_without_usage: '请求未完成',
        other: '请求异常'
      }
    },
    policy: {
      title: '断流免扣设置',
      scope: 'Claude Messages 流式请求从本站接入起等待首段有效内容满 60 秒，或有效内容之间连续停顿满 45 秒，断开时本次全免。排队和重试计入等待，心跳不重置计时。',
      legacy: '对新请求使用旧版勾选规则',
      waive_before_content: '尚未收到内容就断开',
      waive_unverified_output: '收到部分内容后断开，输出量无法核实',
      waive_verified_output: '断开前的输出量可核实',
      effect: '新版对时限内有对端断开证据的请求，按核实的输入、缓存及已写出且可核实的输出结算。证据不足暂免待核，上游故障全免。历史减免按原记录保留。',
      retry: '重新加载',
      saved: '已保存断流免扣设置'
    },
    kind: {
      disconnect_timing_exceeded: '等待达到约定时限，全额免扣',
      disconnect_timing_review: '断开原因待核，暂免扣费',
      disconnect_timing_input_only: '时限内断开，仅计输入和缓存',
      disconnect_timing_verified: '时限内断开，按已核实用量结算',
      waived_upstream_incomplete: '上游中途断开，用户没收到完整回复',
      waived_client_gone: '网关写出内容前，下游连接断开',
      waived_unverified_usage: '客户中途断开，输出量无法核实',
      waived_verified_usage: '客户断开，已免扣可核实的用量',
      upstream_error_event: '上游返回错误（如余额不足），请求失败',
      cut_without_usage: '已发往上游，没拿到用量就结束（上游可能已计费）'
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
      line1: '「上游实扣」来自上游 sub2api 的 /v1/usage 日账单；「按我方记录应扣」= 我方用量记录的标准成本 × 上游倍率。',
      line2: '上游实扣明显高于应扣、或请求数比我方多时标记为待核对。共用同一上游 key 的账号合并对账。当天数据仍在累计，次日才下结论。',
      line3: '用户请求失败（上游中途断开、用户收到内容前就断开、上游报错）时我们不向用户收费，并把这些请求记入明细，方便导出给上游申诉。'
    }
  }
}
