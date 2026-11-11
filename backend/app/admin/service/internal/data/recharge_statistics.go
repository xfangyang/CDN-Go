package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	appviewer "cdn-go/pkg/entgo/viewer"

	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func rechargeInterval(interval pb.RechargeStatisticsInterval) (string, error) {
	switch interval {
	case pb.RechargeStatisticsInterval_RECHARGE_STATISTICS_INTERVAL_UNSPECIFIED,
		pb.RechargeStatisticsInterval_RECHARGE_STATISTICS_INTERVAL_DAY:
		return "day", nil
	case pb.RechargeStatisticsInterval_RECHARGE_STATISTICS_INTERVAL_MONTH:
		return "month", nil
	case pb.RechargeStatisticsInterval_RECHARGE_STATISTICS_INTERVAL_YEAR:
		return "year", nil
	default:
		return "", pb.ErrorFinanceErrorReasonInvalidRequest("充值统计汇总周期无效")
	}
}

func (r *FinanceRepo) rechargeStatisticsTimeZone(ctx context.Context) (string, error) {
	ctx = appviewer.NewSystemViewerContext(ctx)
	setting, err := r.client.CDNSetting.Query().Where(cdnsetting.SectionEQ("site"), cdnsetting.KeyEQ("default")).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return "", err
	}
	zone := "Asia/Shanghai"
	if setting != nil {
		if stored, present := setting.ValueJSON["timeZone"]; present {
			name, ok := stored.(string)
			if !ok {
				return "", pb.ErrorFinanceErrorReasonStatisticsTimeZoneInvalid("请在站点设置中配置有效的 IANA 时区")
			}
			if name != "" {
				zone = name
			}
		}
	}
	if zone == "Local" {
		return "", pb.ErrorFinanceErrorReasonStatisticsTimeZoneInvalid("请在站点设置中配置有效的 IANA 时区")
	}
	if _, err = time.LoadLocation(zone); err != nil {
		return "", pb.ErrorFinanceErrorReasonStatisticsTimeZoneInvalid("请在站点设置中配置有效的 IANA 时区").WithCause(err)
	}
	supported, err := postgresSupportsTimeZone(ctx, r.client, zone)
	if err != nil {
		return "", err
	}
	if !supported {
		return "", pb.ErrorFinanceErrorReasonStatisticsTimeZoneInvalid("请在站点设置中配置有效的 IANA 时区")
	}
	return zone, nil
}

func postgresSupportsTimeZone(ctx context.Context, client *ent.Client, zone string) (supported bool, err error) {
	rows, err := client.QueryContext(ctx, "SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_timezone_names WHERE name = $1)", zone)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if !rows.Next() {
		return false, errors.Join(fmt.Errorf("missing PostgreSQL time zone validation result"), rows.Err())
	}
	if err = rows.Scan(&supported); err != nil {
		return false, err
	}
	return supported, rows.Err()
}

// GetRechargeStatisticsTimeZone provides the same validated zone used to group the statistics (U-073).
func (r *FinanceRepo) GetRechargeStatisticsTimeZone(ctx context.Context) (*pb.RechargeStatisticsTimeZoneResponse, error) {
	zone, err := r.rechargeStatisticsTimeZone(ctx)
	if err != nil {
		return nil, err
	}
	return &pb.RechargeStatisticsTimeZoneResponse{TimeZone: zone}, nil
}

// postgresTimeCeiling preserves exact comparisons with the stored microsecond timestamps.
func postgresTimeCeiling(value time.Time) time.Time {
	floor := value.Truncate(time.Microsecond)
	if floor.Before(value) {
		return floor.Add(time.Microsecond)
	}
	return floor
}

// RechargeStatistics groups credited USDT transfers by the deployment calendar (U-070, U-073).
func (r *FinanceRepo) RechargeStatistics(ctx context.Context, req *pb.RechargeStatisticsRequest) (result *pb.RechargeStatisticsResponse, err error) {
	requestedZone := req.GetTimeZone()
	if requestedZone == "" {
		return nil, pb.ErrorFinanceErrorReasonStatisticsTimeZoneInvalid("请提供主控当前生效的统计时区")
	}
	zone, err := r.rechargeStatisticsTimeZone(ctx)
	if err != nil {
		return nil, err
	}
	if requestedZone != zone {
		return nil, pb.ErrorFinanceErrorReasonStatisticsTimeZoneChanged("主控站点时区已变更，请刷新统计筛选后重试")
	}
	start, end := req.GetStartAt(), req.GetEndAt()
	if !start.IsValid() || !end.IsValid() || !start.AsTime().Before(end.AsTime()) {
		return nil, pb.ErrorFinanceErrorReasonInvalidRequest("请输入有效的充值统计时间范围")
	}
	interval, err := rechargeInterval(req.GetInterval())
	if err != nil {
		return nil, err
	}
	ctx = appviewer.NewSystemViewerContext(ctx)
	if req.UserId != nil {
		if err = financeCustomerExists(ctx, r.client, req.GetUserId()); err != nil {
			return nil, err
		}
	}
	const statement = `
		SELECT date_trunc($1::text, paid_at, $2::text) AS period, count(*), sum(received_amount)::text
		FROM cdn_order
		WHERE type = 'RECHARGE' AND status = 'APPROVED' AND paid_at >= $3 AND paid_at < $4
			AND ($5::bigint = 0 OR user_id = $5)
		GROUP BY period
		ORDER BY period`
	rows, err := r.client.QueryContext(ctx, statement, interval, zone, postgresTimeCeiling(start.AsTime()), postgresTimeCeiling(end.AsTime()), int64(req.GetUserId()))
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out := &pb.RechargeStatisticsResponse{Currency: biz.FinanceCurrency, TimeZone: zone}
	total := decimal.Zero
	for rows.Next() {
		var bucket pb.RechargeStatisticsBucket
		var period time.Time
		var raw string
		if err = rows.Scan(&period, &bucket.ApprovedCount, &raw); err != nil {
			return nil, err
		}
		amount, err := decimal.NewFromString(raw)
		if err != nil {
			return nil, err
		}
		bucket.StartAt, bucket.Amount = timestamppb.New(period), amount.String()
		out.Items = append(out.Items, &bucket)
		out.ApprovedCount += bucket.ApprovedCount
		total = total.Add(amount)
	}
	out.Amount = total.String()
	return out, rows.Err()
}
