package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type upstreamBillingAuditRepository struct {
	db *sql.DB
}

func NewUpstreamBillingAuditRepository(db *sql.DB) service.UpstreamBillingAuditRepository {
	return &upstreamBillingAuditRepository{db: db}
}

func ubaNullString(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}

func (r *upstreamBillingAuditRepository) InsertAnomaly(ctx context.Context, a *service.UpstreamBillingAnomaly) error {
	var est any
	if a.EstimatedUpstreamCost != nil {
		est = *a.EstimatedUpstreamCost
	}
	detail := a.Detail
	if len(detail) > 2000 {
		detail = detail[:2000]
	}
	return r.db.QueryRowContext(ctx, `
		INSERT INTO upstream_billing_anomalies (
			created_at, account_id, user_id, api_key_id, group_id, request_id, upstream_request_id, model,
			kind, detail, input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens,
			estimated_upstream_cost, waived_downstream_cost, status, note
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
		RETURNING id`,
		a.CreatedAt, a.AccountID, nullInt64Ptr(a.UserID), nullInt64Ptr(a.APIKeyID), nullInt64Ptr(a.GroupID),
		ubaNullString(ubaTruncate(a.RequestID, 128)), ubaNullString(ubaTruncate(a.UpstreamRequestID, 128)), ubaNullString(ubaTruncate(a.Model, 128)),
		a.Kind, ubaNullString(detail), a.InputTokens, a.OutputTokens, a.CacheCreationTokens, a.CacheReadTokens,
		est, a.WaivedDownstreamCost, a.Status, ubaNullString(a.Note),
	).Scan(&a.ID)
}

func ubaTruncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func anomalyWhere(f service.UpstreamBillingAnomalyFilter) (string, []any) {
	conds := []string{"1=1"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.AccountID != nil {
		add("account_id = $%d", *f.AccountID)
	}
	if f.UserID != nil {
		add("user_id = $%d", *f.UserID)
	}
	if f.Kind != "" {
		add("kind = $%d", f.Kind)
	}
	if f.Status != "" {
		add("status = $%d", f.Status)
	}
	if f.RequestID != "" {
		add("(request_id = $%[1]d OR upstream_request_id = $%[1]d)", f.RequestID)
	}
	if f.BeforeID != nil {
		add("id < $%d", *f.BeforeID)
	}
	if f.Start != nil {
		add("created_at >= $%d", *f.Start)
	}
	if f.End != nil {
		add("created_at < $%d", *f.End)
	}
	return strings.Join(conds, " AND "), args
}

func (r *upstreamBillingAuditRepository) ListAnomalies(ctx context.Context, f service.UpstreamBillingAnomalyFilter) ([]service.UpstreamBillingAnomaly, int64, error) {
	where, args := anomalyWhere(f)
	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM upstream_billing_anomalies WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limitArgs := append(append([]any{}, args...), f.PageSize, (f.Page-1)*f.PageSize)
	order := "a.created_at DESC, a.id DESC"
	if f.ScanByID {
		order = "a.id DESC"
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		WITH page AS (
			SELECT * FROM upstream_billing_anomalies a WHERE %s
			ORDER BY %s LIMIT $%d OFFSET $%d
		)
		SELECT a.id, a.created_at, a.account_id, a.user_id, a.api_key_id, a.group_id, COALESCE(a.request_id,''), COALESCE(a.upstream_request_id,''),
			COALESCE(a.model,''), a.kind, COALESCE(a.detail,''), a.input_tokens, a.output_tokens, a.cache_creation_tokens, a.cache_read_tokens,
			a.estimated_upstream_cost, a.waived_downstream_cost, a.status, COALESCE(a.note,''), a.resolved_at,
			u.actual_cost, u.delivered_output_tokens, u.id, u.rate_multiplier,
			u.input_cost, u.cache_creation_cost, u.cache_read_cost, u.output_cost
		FROM page a LEFT JOIN usage_logs u ON a.kind <> 'upstream_error_event'
			AND u.request_id = a.request_id AND u.api_key_id = a.api_key_id AND u.account_id = a.account_id
		ORDER BY %s`, where, order, len(args)+1, len(args)+2, order), limitArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.UpstreamBillingAnomaly{}
	for rows.Next() {
		var a service.UpstreamBillingAnomaly
		var userID, keyID, groupID sql.NullInt64
		var est sql.NullFloat64
		var resolved sql.NullTime
		if err := rows.Scan(&a.ID, &a.CreatedAt, &a.AccountID, &userID, &keyID, &groupID, &a.RequestID, &a.UpstreamRequestID,
			&a.Model, &a.Kind, &a.Detail, &a.InputTokens, &a.OutputTokens, &a.CacheCreationTokens, &a.CacheReadTokens,
			&est, &a.WaivedDownstreamCost, &a.Status, &a.Note, &resolved, &a.SiteActualCost, &a.DeliveredOutputTokens,
			&a.UsageLogID, &a.RateMultiplier, &a.InputCost, &a.CacheCreationCost, &a.CacheReadCost, &a.OutputCost); err != nil {
			return nil, 0, err
		}
		if userID.Valid {
			v := userID.Int64
			a.UserID = &v
		}
		if keyID.Valid {
			v := keyID.Int64
			a.APIKeyID = &v
		}
		if groupID.Valid {
			v := groupID.Int64
			a.GroupID = &v
		}
		if est.Valid {
			v := est.Float64
			a.EstimatedUpstreamCost = &v
		}
		if resolved.Valid {
			v := resolved.Time
			a.ResolvedAt = &v
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

func (r *upstreamBillingAuditRepository) SummarizeAnomalies(ctx context.Context, f service.UpstreamBillingAnomalyFilter) ([]service.UpstreamBillingAnomalySummary, error) {
	where, args := anomalyWhere(f)
	rows, err := r.db.QueryContext(ctx, `
		SELECT account_id, COUNT(*), COALESCE(SUM(estimated_upstream_cost),0), COALESCE(SUM(waived_downstream_cost),0)
		FROM upstream_billing_anomalies WHERE `+where+`
		GROUP BY account_id ORDER BY 3 DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.UpstreamBillingAnomalySummary{}
	for rows.Next() {
		var s service.UpstreamBillingAnomalySummary
		if err := rows.Scan(&s.AccountID, &s.Requests, &s.EstimatedUpstreamCost, &s.WaivedDownstreamCost); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *upstreamBillingAuditRepository) UpdateAnomalyStatus(ctx context.Context, ids []int64, status, note string) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE upstream_billing_anomalies
		SET status = $1::varchar,
			note = CASE WHEN $2::text = '' THEN note ELSE $2::text END,
			resolved_at = CASE WHEN $1::varchar IN ('resolved','ignored') THEN NOW() ELSE NULL END
		WHERE id = ANY($3::bigint[])`, status, note, pq.Array(ids))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// LocalDailyUsage 本地按日聚合：usage_logs（含免扣记录，免扣记录 actual_cost=0 但 total_cost 保留）
// 与台账中没有 usage_log 的上游错误事件请求数。
func (r *upstreamBillingAuditRepository) LocalDailyUsage(ctx context.Context, accountIDs []int64, start, end time.Time, tz string) ([]service.UpstreamLocalDailyUsage, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH u AS (
			SELECT to_char(created_at AT TIME ZONE $4::text, 'YYYY-MM-DD') AS d,
				COUNT(*) AS req, COALESCE(SUM(total_cost),0) AS cost, SUM(actual_cost) AS site_actual,
				COUNT(*) FILTER (WHERE stream_billing_waive_reason IS NOT NULL AND actual_cost > 0) AS charged_waived
			FROM usage_logs
			WHERE account_id = ANY($1::bigint[]) AND created_at >= $2 AND created_at < $3
			GROUP BY 1
		), a AS (
			SELECT to_char(created_at AT TIME ZONE $4::text, 'YYYY-MM-DD') AS d,
				COUNT(*) FILTER (WHERE kind NOT IN ($5::varchar, $6::varchar) AND (kind NOT IN ('disconnect_timing_verified','disconnect_timing_input_only') OR waived_downstream_cost > 0)) AS waived_req,
				COALESCE(SUM(estimated_upstream_cost) FILTER (WHERE kind NOT IN ($5::varchar, $6::varchar) AND (kind NOT IN ('disconnect_timing_verified','disconnect_timing_input_only') OR waived_downstream_cost > 0)),0) AS waived_cost,
				COUNT(*) FILTER (WHERE kind <> $6::varchar) AS anomaly_req, SUM(waived_downstream_cost) AS site_waived,
				COUNT(*) FILTER (WHERE kind = $6::varchar) AS cut_req
			FROM upstream_billing_anomalies
			WHERE account_id = ANY($1::bigint[]) AND created_at >= $2 AND created_at < $3
			GROUP BY 1
		)
		SELECT COALESCE(u.d, a.d), COALESCE(u.req,0), COALESCE(u.cost,0), COALESCE(a.waived_req,0), COALESCE(a.waived_cost,0), COALESCE(a.anomaly_req,0), COALESCE(u.charged_waived,0),
			COALESCE(u.site_actual,0), COALESCE(a.site_waived,0), COALESCE(a.cut_req,0)
		FROM u FULL OUTER JOIN a ON a.d = u.d`, pq.Array(accountIDs), start, end, tz, service.UpstreamAnomalyStreamErrorEvent, service.UpstreamAnomalyCutWithoutUsage)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.UpstreamLocalDailyUsage{}
	for rows.Next() {
		var l service.UpstreamLocalDailyUsage
		if err := rows.Scan(&l.UsageDate, &l.Requests, &l.Cost, &l.WaivedRequests, &l.WaivedCost, &l.AnomalyRequests, &l.ChargedWaivedRequests, &l.SiteActualCost, &l.SiteWaivedCost, &l.CutRequests); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *upstreamBillingAuditRepository) UpsertReconciliation(ctx context.Context, x *service.UpstreamBillingReconciliation) error {
	var bal, exp, obs any
	if x.UpstreamBalance != nil {
		bal = *x.UpstreamBalance
	}
	if x.ExpectedRate != nil {
		exp = *x.ExpectedRate
	}
	if x.ObservedRate != nil {
		obs = *x.ObservedRate
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO upstream_billing_reconciliations (
			account_id, usage_date, upstream_requests, upstream_cost, upstream_actual_cost, upstream_balance,
			local_requests, local_cost, local_waived_requests, local_waived_cost, anomaly_requests,
			expected_rate, observed_rate, status, message, checked_at, site_actual_cost, site_waived_cost,
			member_account_ids, cut_requests
		) VALUES ($1,$2::date,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19::bigint[],$20)
		ON CONFLICT (account_id, usage_date) DO UPDATE SET
			upstream_requests = EXCLUDED.upstream_requests,
			upstream_cost = EXCLUDED.upstream_cost,
			upstream_actual_cost = EXCLUDED.upstream_actual_cost,
			upstream_balance = COALESCE(EXCLUDED.upstream_balance, upstream_billing_reconciliations.upstream_balance),
			local_requests = EXCLUDED.local_requests,
			local_cost = EXCLUDED.local_cost,
			local_waived_requests = EXCLUDED.local_waived_requests,
			local_waived_cost = EXCLUDED.local_waived_cost,
			anomaly_requests = EXCLUDED.anomaly_requests,
			expected_rate = EXCLUDED.expected_rate,
			observed_rate = EXCLUDED.observed_rate,
			status = EXCLUDED.status,
			message = EXCLUDED.message,
			checked_at = EXCLUDED.checked_at,
			site_actual_cost = EXCLUDED.site_actual_cost,
			site_waived_cost = EXCLUDED.site_waived_cost,
			member_account_ids = EXCLUDED.member_account_ids,
			cut_requests = EXCLUDED.cut_requests`,
		x.AccountID, x.UsageDate, x.UpstreamRequests, x.UpstreamCost, x.UpstreamActualCost, bal,
		x.LocalRequests, x.LocalCost, x.LocalWaivedRequests, x.LocalWaivedCost, x.AnomalyRequests,
		exp, obs, x.Status, x.Message, x.CheckedAt, x.SiteActualCost, x.SiteWaivedCost,
		pq.Array(nonNilIDs(x.MemberAccountIDs, x.AccountID)), x.CutRequests)
	return err
}

func nonNilIDs(ids []int64, fallback int64) []int64 {
	if len(ids) == 0 {
		return []int64{fallback}
	}
	return ids
}

// DeleteReconciliations 删除被合并进其他上游的账号的旧对账行。
func (r *upstreamBillingAuditRepository) DeleteReconciliations(ctx context.Context, accountIDs []int64) error {
	if len(accountIDs) == 0 {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM upstream_billing_reconciliations WHERE account_id = ANY($1::bigint[])`, pq.Array(accountIDs))
	return err
}

func (r *upstreamBillingAuditRepository) ListReconciliations(ctx context.Context, f service.UpstreamBillingReconciliationFilter) ([]service.UpstreamBillingReconciliation, error) {
	conds := []string{"1=1"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.AccountID != nil {
		add("account_id = $%d", *f.AccountID)
	}
	if f.Start != nil {
		add("usage_date >= $%d::date", f.Start.Format("2006-01-02"))
	}
	if f.End != nil {
		add("usage_date <= $%d::date", f.End.Format("2006-01-02"))
	}
	if f.OnlyIssue {
		conds = append(conds, "status NOT IN ('ok','in_progress')")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT account_id, to_char(usage_date,'YYYY-MM-DD'), upstream_requests, upstream_cost, upstream_actual_cost, upstream_balance,
			local_requests, local_cost, local_waived_requests, local_waived_cost, anomaly_requests,
			expected_rate, observed_rate, status, COALESCE(message,''), checked_at, site_actual_cost, site_waived_cost,
			member_account_ids, cut_requests
		FROM upstream_billing_reconciliations WHERE `+strings.Join(conds, " AND ")+`
		ORDER BY usage_date DESC, account_id ASC LIMIT 2000`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.UpstreamBillingReconciliation{}
	for rows.Next() {
		var x service.UpstreamBillingReconciliation
		var bal, exp, obs sql.NullFloat64
		var members pq.Int64Array
		if err := rows.Scan(&x.AccountID, &x.UsageDate, &x.UpstreamRequests, &x.UpstreamCost, &x.UpstreamActualCost, &bal,
			&x.LocalRequests, &x.LocalCost, &x.LocalWaivedRequests, &x.LocalWaivedCost, &x.AnomalyRequests,
			&exp, &obs, &x.Status, &x.Message, &x.CheckedAt, &x.SiteActualCost, &x.SiteWaivedCost,
			&members, &x.CutRequests); err != nil {
			return nil, err
		}
		x.MemberAccountIDs = []int64(members)
		if bal.Valid {
			v := bal.Float64
			x.UpstreamBalance = &v
		}
		if exp.Valid {
			v := exp.Float64
			x.ExpectedRate = &v
		}
		if obs.Valid {
			v := obs.Float64
			x.ObservedRate = &v
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SiteRequestDailyUsage 按本站每一条请求累计：上游扣额 = 该请求标准成本 × 所属上游倍率，
// 与该请求实际向用户扣款逐条比较。只统计本站记录的请求，不受共用同一上游 key 的其他站点影响。
func (r *upstreamBillingAuditRepository) SiteRequestDailyUsage(ctx context.Context, accountIDs []int64, rates []float64, start, end time.Time, tz string) ([]service.SiteRequestUsageRow, error) {
	if len(accountIDs) == 0 || len(accountIDs) != len(rates) {
		return []service.SiteRequestUsageRow{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		WITH rate AS (
			SELECT * FROM unnest($1::bigint[], $2::float8[]) AS t(account_id, rate)
		), u AS (
			SELECT l.account_id, to_char(l.created_at AT TIME ZONE $5::text, 'YYYY-MM-DD') AS d,
				COUNT(*) AS req,
				COALESCE(SUM(l.actual_cost), 0) AS user_charged,
				COALESCE(SUM(l.total_cost * rate.rate), 0) AS upstream_charged,
				COUNT(*) FILTER (WHERE l.actual_cost < l.total_cost * rate.rate - 1e-9) AS loss_req,
				COALESCE(SUM(l.total_cost * rate.rate - l.actual_cost) FILTER (WHERE l.actual_cost < l.total_cost * rate.rate - 1e-9), 0) AS loss_amount
			FROM usage_logs l JOIN rate ON rate.account_id = l.account_id
			WHERE l.created_at >= $3 AND l.created_at < $4
			GROUP BY 1, 2
		), a AS (
			SELECT x.account_id, to_char(x.created_at AT TIME ZONE $5::text, 'YYYY-MM-DD') AS d,
				COUNT(*) FILTER (WHERE x.waived_downstream_cost > 0) AS waived_req,
				COALESCE(SUM(x.waived_downstream_cost), 0) AS waived_user,
				COUNT(*) FILTER (WHERE x.kind = $6::varchar) AS cut_req
			FROM upstream_billing_anomalies x JOIN rate ON rate.account_id = x.account_id
			WHERE x.created_at >= $3 AND x.created_at < $4
			GROUP BY 1, 2
		)
		SELECT COALESCE(u.account_id, a.account_id), COALESCE(u.d, a.d),
			COALESCE(u.req, 0), COALESCE(u.user_charged, 0), COALESCE(u.upstream_charged, 0),
			COALESCE(u.loss_req, 0), COALESCE(u.loss_amount, 0),
			COALESCE(a.waived_req, 0), COALESCE(a.waived_user, 0), COALESCE(a.cut_req, 0)
		FROM u FULL OUTER JOIN a ON a.account_id = u.account_id AND a.d = u.d`,
		pq.Array(accountIDs), pq.Array(rates), start, end, tz, service.UpstreamAnomalyCutWithoutUsage)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.SiteRequestUsageRow{}
	for rows.Next() {
		var x service.SiteRequestUsageRow
		if err := rows.Scan(&x.AccountID, &x.UsageDate, &x.Requests, &x.UserCharged, &x.UpstreamCharged,
			&x.LossRequests, &x.LossAmount, &x.WaivedRequests, &x.WaivedUserAmount, &x.CutRequests); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
