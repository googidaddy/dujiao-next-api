package gormstore

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	apicredentialcontract "github.com/dujiao-next/internal/modules/apicredential/contract"
	apicredentialdomain "github.com/dujiao-next/internal/modules/apicredential/domain"
	downstreamcallbackdomain "github.com/dujiao-next/internal/modules/downstreamcallback/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func (b *Bridge) netRechargedAmount(userID uint, rawTotalRecharged decimal.Decimal) decimal.Decimal {
	net := rawTotalRecharged.Round(2)
	if b == nil || b.db == nil || userID == 0 || net.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero
	}
	if b.db.Migrator().HasTable(&walletdomain.RechargeOrder{}) {
		var refundedSum decimal.Decimal
		if err := b.db.Model(&walletdomain.RechargeOrder{}).
			Select("COALESCE(SUM(refunded_amount), 0)").
			Where("user_id = ? AND refunded_amount > 0 AND deleted_at IS NULL", userID).
			Scan(&refundedSum).Error; err == nil && refundedSum.IsPositive() {
			net = net.Sub(refundedSum).Round(2)
		}
	}
	if net.IsNegative() {
		return decimal.Zero
	}
	return net
}

var (
	_ apicredentialcontract.PolicyProvider = (*Bridge)(nil)
	_ supplypoolcontract.TraceBridge       = (*Bridge)(nil)
)

// EvaluateApplicant 计算用户申请 API 凭证的达标状态（累计消费 >= 阈值 OR 累计充值 >= 阈值）及可选 apidoc 外链。
func (b *Bridge) EvaluateApplicant(userID uint, hasApprovedCredential bool) (apicredentialcontract.ApplicantEligibility, error) {
	cfg := settingsintegration.DefaultApiCredentialConfig()
	if b.settings != nil {
		if loaded, err := b.settings.GetApiCredentialConfig(); err == nil {
			cfg = loaded
		}
	}
	threshold := cfg.MinSpendOrRecharge.Round(2)

	var spent, recharged decimal.Decimal
	if userID > 0 && b.db != nil {
		var u userdomain.User
		if err := b.db.Select("id", "total_spent", "total_recharged").Where("id = ? AND deleted_at IS NULL", userID).First(&u).Error; err == nil {
			spent = u.TotalSpent.Decimal.Round(2)
			if spent.IsNegative() {
				spent = decimal.Zero
			}
			recharged = b.netRechargedAmount(userID, u.TotalRecharged.Decimal)
		}
	}

	eligible := threshold.LessThanOrEqual(decimal.Zero) ||
		spent.GreaterThanOrEqual(threshold) ||
		recharged.GreaterThanOrEqual(threshold)

	docURL := ""
	if (eligible || hasApprovedCredential) && cfg.ApiDocURL != "" {
		docURL = cfg.ApiDocURL
	}

	return apicredentialcontract.ApplicantEligibility{
		Eligible:       eligible,
		Threshold:      threshold.StringFixed(2),
		TotalSpent:     spent.StringFixed(2),
		TotalRecharged: recharged.StringFixed(2),
		ApiDocURL:      docURL,
	}, nil
}

// ResolveTargetUser 按用户 ID 或邮箱解析有效注册用户 ID，供后台手动指定开通代理使用。
func (b *Bridge) ResolveTargetUser(userID uint, email string) (uint, error) {
	if b == nil || b.db == nil {
		return 0, apicredentialcontract.ErrTargetUserNotFound
	}
	var u userdomain.User
	if userID > 0 {
		if err := b.db.Select("id").Where("id = ? AND deleted_at IS NULL", userID).First(&u).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return 0, apicredentialcontract.ErrTargetUserNotFound
			}
			return 0, err
		}
		return u.ID, nil
	}
	cleanEmail := strings.TrimSpace(email)
	if cleanEmail == "" {
		return 0, apicredentialcontract.ErrTargetUserNotFound
	}
	if err := b.db.Select("id").Where("LOWER(email) = LOWER(?) AND deleted_at IS NULL", cleanEmail).First(&u).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, apicredentialcontract.ErrTargetUserNotFound
		}
		return 0, err
	}
	return u.ID, nil
}

// GetAgentBuyerContext 读取 API 代理买家的累计消费/充值额与特批锁定等级。
func (b *Bridge) GetAgentBuyerContext(userID, credentialID uint) (*supplypoolcontract.AgentBuyerContext, error) {
	if b == nil || b.db == nil || userID == 0 {
		return nil, nil
	}
	var u userdomain.User
	if err := b.db.Select("id", "email", "total_spent", "total_recharged").
		Where("id = ? AND deleted_at IS NULL", userID).
		First(&u).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	netSpent := u.TotalSpent.Decimal.Round(2)
	if netSpent.IsNegative() {
		netSpent = decimal.Zero
	}
	ctx := &supplypoolcontract.AgentBuyerContext{
		UserID:         u.ID,
		Email:          u.Email,
		TotalSpent:     netSpent,
		TotalRecharged: b.netRechargedAmount(u.ID, u.TotalRecharged.Decimal),
	}

	if b.db.Migrator().HasTable(&apicredentialdomain.ApiCredential{}) {
		var cred apicredentialdomain.ApiCredential
		var err error
		if credentialID > 0 {
			err = b.db.Where("id = ? AND user_id = ? AND deleted_at IS NULL", credentialID, userID).First(&cred).Error
		} else {
			err = b.db.Where("user_id = ? AND deleted_at IS NULL", userID).First(&cred).Error
		}
		if err == nil {
			ctx.CredentialID = cred.ID
			ctx.CredentialActive = cred.Status == constants.ApiCredentialStatusApproved && cred.IsActive
			ctx.OverrideAgentTierID = cred.OverrideAgentTierID
		}
	}
	return ctx, nil
}

// ListOrderTraceSummaries 单页批量查询一组订单的上下游代理与智能供货池摘要，零 N+1 开销。
func (b *Bridge) ListOrderTraceSummaries(
	orderIDs []uint,
	connNames map[uint]string,
	tiers []supplypooldomain.AgentTier,
) (map[uint]supplypoolcontract.OrderTraceSummary, error) {
	result := make(map[uint]supplypoolcontract.OrderTraceSummary, len(orderIDs))
	if b == nil || b.db == nil || len(orderIDs) == 0 {
		return result, nil
	}

	var orders []orderdomain.Order
	if err := b.db.Preload("Items").Preload("Children.Items").
		Where("id IN ? AND deleted_at IS NULL", orderIDs).
		Find(&orders).Error; err != nil {
		return result, err
	}
	if len(orders) == 0 {
		return result, nil
	}

	rootIDs := make([]uint, 0, len(orders))
	leafIDs := make([]uint, 0, len(orders)*2)
	orderRootMap := make(map[uint]uint, len(orders))
	orderLeafMap := make(map[uint][]uint, len(orders))

	for _, ord := range orders {
		rID := ord.ID
		if ord.ParentID != nil && *ord.ParentID > 0 {
			rID = *ord.ParentID
		}
		orderRootMap[ord.ID] = rID
		rootIDs = append(rootIDs, rID)
		if len(ord.Children) > 0 {
			leaves := make([]uint, 0, len(ord.Children))
			for _, ch := range ord.Children {
				leaves = append(leaves, ch.ID)
				leafIDs = append(leafIDs, ch.ID)
			}
			orderLeafMap[ord.ID] = leaves
		} else {
			orderLeafMap[ord.ID] = []uint{ord.ID}
			leafIDs = append(leafIDs, ord.ID)
		}
	}

	refByRoot := make(map[uint]downstreamcallbackdomain.OrderRef)
	credIDs := make([]uint, 0)
	if b.db.Migrator().HasTable(&downstreamcallbackdomain.OrderRef{}) {
		var refs []downstreamcallbackdomain.OrderRef
		if err := b.db.Where("order_id IN ?", rootIDs).Find(&refs).Error; err == nil {
			for _, r := range refs {
				refByRoot[r.OrderID] = r
				if r.ApiCredentialID > 0 {
					credIDs = append(credIDs, r.ApiCredentialID)
				}
			}
		}
	}

	credByID := make(map[uint]apicredentialdomain.ApiCredential)
	agentUserIDs := make([]uint, 0)
	if len(credIDs) > 0 && b.db.Migrator().HasTable(&apicredentialdomain.ApiCredential{}) {
		var creds []apicredentialdomain.ApiCredential
		if err := b.db.Where("id IN ?", credIDs).Find(&creds).Error; err == nil {
			for _, c := range creds {
				credByID[c.ID] = c
				if c.UserID > 0 {
					agentUserIDs = append(agentUserIDs, c.UserID)
				}
			}
		}
	}

	userByID := make(map[uint]userdomain.User)
	if len(agentUserIDs) > 0 {
		var users []userdomain.User
		if err := b.db.Select("id", "total_spent", "total_recharged").Where("id IN ?", agentUserIDs).Find(&users).Error; err == nil {
			for _, u := range users {
				userByID[u.ID] = u
			}
		}
	}

	plansByLeaf := make(map[uint]supplypooldomain.PoolPlan)
	if b.db.Migrator().HasTable(&supplypooldomain.PoolPlan{}) {
		var plans []supplypooldomain.PoolPlan
		if err := b.db.Where("local_order_id IN ? AND deleted_at IS NULL", leafIDs).
			Preload("Legs", "deleted_at IS NULL").
			Find(&plans).Error; err == nil {
			for _, p := range plans {
				plansByLeaf[p.LocalOrderID] = p
			}
		}
	}

	procByLeaf := make(map[uint]procurementdomain.Order)
	if b.db.Migrator().HasTable(&procurementdomain.Order{}) {
		var procs []procurementdomain.Order
		if err := b.db.Where("local_order_id IN ? AND deleted_at IS NULL", leafIDs).Find(&procs).Error; err == nil {
			for _, pr := range procs {
				procByLeaf[pr.LocalOrderID] = pr
			}
		}
	}

	snapsByLeaf := make(map[uint]supplypooldomain.OrderCostSnapshot)
	if b.db.Migrator().HasTable(&supplypooldomain.OrderCostSnapshot{}) {
		var snaps []supplypooldomain.OrderCostSnapshot
		if err := b.db.Where("order_id IN ?", leafIDs).Find(&snaps).Error; err == nil {
			for _, sn := range snaps {
				snapsByLeaf[sn.OrderID] = sn
			}
		}
	}

	for _, ord := range orders {
		sum := supplypoolcontract.OrderTraceSummary{
			OrderID:    ord.ID,
			SourceType: "retail",
			SupplyMode: "local",
		}
		if ord.ResellerID != nil && *ord.ResellerID > 0 {
			sum.SourceType = "reseller"
			sum.ResellerDomain = ord.ResellerDomain
		}
		if ref, ok := refByRoot[orderRootMap[ord.ID]]; ok {
			sum.SourceType = "agent_api"
			sum.ApiCredentialID = ref.ApiCredentialID
			sum.DownstreamOrderNo = ref.DownstreamOrderNo
			sum.CallbackStatus = ref.CallbackStatus
			if tierLabel := extractOrderAgentTierSnapshot(ord); tierLabel != "" {
				sum.AgentTierName = tierLabel
			} else if cred, cOK := credByID[ref.ApiCredentialID]; cOK {
				u := userByID[cred.UserID]
				if matched := supplypooldomain.MatchHighestAgentTier(tiers, u.TotalSpent.Decimal, u.TotalRecharged.Decimal, cred.OverrideAgentTierID); matched != nil {
					sum.AgentTierName = pickTierPrimaryName(matched.NameJSON)
				}
			}
		}

		leaves := orderLeafMap[ord.ID]
		connSeen := make(map[string]bool)
		var connList []string
		supplyCost := decimal.Zero
		hasPool := false
		hasMapping := false

		for _, leafID := range leaves {
			if plan, ok := plansByLeaf[leafID]; ok {
				hasPool = true
				sum.SupplyPlanStatus = plan.Status
				sum.SupplyLegCount += len(plan.Legs)
				supplyCost = supplyCost.Add(plan.ActualCostTotal.Decimal)
				for _, leg := range plan.Legs {
					cName := connNames[leg.ConnectionID]
					if cName == "" {
						cName = "#" + uintToStr(leg.ConnectionID)
					}
					if !connSeen[cName] {
						connSeen[cName] = true
						connList = append(connList, cName)
					}
				}
				continue
			}
			if pr, ok := procByLeaf[leafID]; ok {
				hasMapping = true
				sum.SupplyPlanStatus = pr.Status
				sum.SupplyLegCount++
				supplyCost = supplyCost.Add(pr.UpstreamAmount.Decimal)
				cName := connNames[pr.ConnectionID]
				if cName == "" {
					cName = "#" + uintToStr(pr.ConnectionID)
				}
				if !connSeen[cName] {
					connSeen[cName] = true
					connList = append(connList, cName)
				}
			}
		}

		if hasPool {
			sum.SupplyMode = "supply_pool"
			sum.SupplyConnections = connList
			sum.ActualSupplyCost = supplyCost.StringFixed(2)
		} else if hasMapping {
			sum.SupplyMode = "mapping"
			sum.SupplyConnections = connList
			sum.ActualSupplyCost = supplyCost.StringFixed(2)
		} else {
			snapCost := decimal.Zero
			hasConfirmedSnap := false
			for _, leafID := range leaves {
				if sn, ok := snapsByLeaf[leafID]; ok {
					if sn.OrderSource == supplypooldomain.OrderSourceAgentWeb && sum.SourceType == "retail" {
						sum.SourceType = "agent_web"
						if sn.AgentTierName != "" {
							sum.AgentTierName = sn.AgentTierName
						}
					}
					if sn.CostConfirmed && sn.TotalCostAmount.Decimal.IsPositive() {
						snapCost = snapCost.Add(sn.TotalCostAmount.Decimal)
						hasConfirmedSnap = true
					}
				}
			}
			if hasConfirmedSnap {
				supplyCost = snapCost.Round(2)
			} else {
				supplyCost = computeOrderItemsSnapshotCost(ord)
			}
			if supplyCost.IsPositive() {
				sum.ActualSupplyCost = supplyCost.StringFixed(2)
			}
		}

		if ord.PaidAt != nil || ord.Status == constants.OrderStatusPaid || ord.Status == constants.OrderStatusFulfilling || ord.Status == constants.OrderStatusDelivered || ord.Status == constants.OrderStatusCompleted {
			netRevenue := ord.TotalAmount.Decimal.Sub(ord.RefundedAmount.Decimal)
			netProfit := netRevenue.Sub(supplyCost).Round(2)
			sum.EstimatedNetProfit = netProfit.StringFixed(2)
		}

		result[ord.ID] = sum
	}

	return result, nil
}

// GetOrderTraceBundle 返回单笔订单完整的「上游供货 -> 本站结算 -> 下游买方」三方穿透拓扑详情。
func (b *Bridge) GetOrderTraceBundle(
	orderID uint,
	connNames map[uint]string,
	tiers []supplypooldomain.AgentTier,
) (*supplypoolcontract.OrderTraceView, error) {
	if b == nil || b.db == nil || orderID == 0 {
		return nil, nil
	}
	var ord orderdomain.Order
	if err := b.db.Preload("Items").Preload("Children.Items").
		Where("id = ? AND deleted_at IS NULL", orderID).
		First(&ord).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	rootID := ord.ID
	if ord.ParentID != nil && *ord.ParentID > 0 {
		rootID = *ord.ParentID
	}
	var leafIDs []uint
	if len(ord.Children) > 0 {
		for _, ch := range ord.Children {
			leafIDs = append(leafIDs, ch.ID)
		}
	} else {
		leafIDs = []uint{ord.ID}
	}

	view := &supplypoolcontract.OrderTraceView{
		OrderID:    ord.ID,
		OrderNo:    ord.OrderNo,
		Currency:   ord.Currency,
		SupplyMode: "local",
		Downstream: supplypoolcontract.OrderTraceDownstreamView{
			SourceType:       "retail",
			UserID:           ord.UserID,
			BuyerEmail:       ord.GuestEmail,
			ResellerID:       ord.ResellerID,
			ResellerDomain:   ord.ResellerDomain,
			PricingHitSource: extractOrderPricingSourceSnapshot(ord),
			AgentTierName:    extractOrderAgentTierSnapshot(ord),
		},
	}

	if ord.ResellerID != nil && *ord.ResellerID > 0 {
		view.Downstream.SourceType = "reseller"
	}

	var buyer userdomain.User
	if ord.UserID > 0 {
		if err := b.db.Select("id", "email", "total_spent", "total_recharged").Where("id = ?", ord.UserID).First(&buyer).Error; err == nil {
			view.Downstream.BuyerEmail = buyer.Email
		}
	}

	if b.db.Migrator().HasTable(&downstreamcallbackdomain.OrderRef{}) {
		var ref downstreamcallbackdomain.OrderRef
		if err := b.db.Where("order_id = ?", rootID).First(&ref).Error; err == nil {
			view.Downstream.SourceType = "agent_api"
			view.Downstream.ApiCredentialID = ref.ApiCredentialID
			view.Downstream.DownstreamOrderNo = ref.DownstreamOrderNo
			view.Downstream.TraceID = ref.TraceID
			view.Downstream.CallbackURL = ref.CallbackURL
			view.Downstream.CallbackStatus = ref.CallbackStatus
			view.Downstream.CallbackRetryCount = ref.CallbackRetryCount
			view.Downstream.LastCallbackAt = ref.LastCallbackAt

			if ref.ApiCredentialID > 0 && b.db.Migrator().HasTable(&apicredentialdomain.ApiCredential{}) {
				var cred apicredentialdomain.ApiCredential
				if cErr := b.db.Where("id = ?", ref.ApiCredentialID).First(&cred).Error; cErr == nil {
					if len(cred.ApiKey) >= 8 {
						view.Downstream.ApiKeyPrefix = cred.ApiKey[:8] + "…"
					} else {
						view.Downstream.ApiKeyPrefix = cred.ApiKey
					}
					if view.Downstream.AgentTierName == "" {
						if matched := supplypooldomain.MatchHighestAgentTier(tiers, buyer.TotalSpent.Decimal, buyer.TotalRecharged.Decimal, cred.OverrideAgentTierID); matched != nil {
							view.Downstream.AgentTierName = pickTierPrimaryName(matched.NameJSON)
						}
					}
				}
			}
		}
	}

	// 计算通道吸收手续费
	feeTotal := decimal.Zero
	if b.db.Migrator().HasTable(&paymentdomain.Payment{}) {
		var pays []paymentdomain.Payment
		if err := b.db.Where("order_id = ? AND status = ? AND deleted_at IS NULL", rootID, constants.PaymentStatusSuccess).Find(&pays).Error; err == nil {
			for _, pay := range pays {
				if pay.FeePolicy == "merchant_absorbed" && pay.FeeAmount.Decimal.IsPositive() {
					feeTotal = feeTotal.Add(pay.FeeAmount.Decimal)
				}
			}
		}
	}

	// 读取供货池计划与分片
	supplyCost := decimal.Zero
	if b.db.Migrator().HasTable(&supplypooldomain.PoolPlan{}) {
		var plans []supplypooldomain.PoolPlan
		if err := b.db.Where("local_order_id IN ? AND deleted_at IS NULL", leafIDs).
			Preload("Legs", func(db *gorm.DB) *gorm.DB {
				return db.Where("deleted_at IS NULL").Order("id ASC")
			}).
			Order("id ASC").
			Find(&plans).Error; err == nil && len(plans) > 0 {
			view.SupplyMode = "supply_pool"
			var sourceIDs []uint
			for _, p := range plans {
				for _, l := range p.Legs {
					if l.SourceID > 0 {
						sourceIDs = append(sourceIDs, l.SourceID)
					}
				}
			}
			sourceMap := make(map[uint]supplypooldomain.PoolSource)
			if len(sourceIDs) > 0 {
				var sources []supplypooldomain.PoolSource
				if sErr := b.db.Unscoped().Where("id IN ?", sourceIDs).Find(&sources).Error; sErr == nil {
					for _, s := range sources {
						sourceMap[s.ID] = s
					}
				}
			}

			for _, p := range plans {
				supplyCost = supplyCost.Add(p.ActualCostTotal.Decimal)
				var snap *supplypooldomain.DecisionSnapshot
				if strings.TrimSpace(p.DecisionSnapshotJSON) != "" {
					var parsed supplypooldomain.DecisionSnapshot
					if jErr := json.Unmarshal([]byte(p.DecisionSnapshotJSON), &parsed); jErr == nil {
						for i := range parsed.Candidates {
							if parsed.Candidates[i].ConnectionName == "" {
								parsed.Candidates[i].ConnectionName = connNames[parsed.Candidates[i].ConnectionID]
							}
						}
						snap = &parsed
					}
				}
				legViews := make([]supplypoolcontract.OrderTraceLegView, 0, len(p.Legs))
				for _, l := range p.Legs {
					src := sourceMap[l.SourceID]
					cName := connNames[l.ConnectionID]
					if cName == "" {
						cName = "#" + uintToStr(l.ConnectionID)
					}
					legViews = append(legViews, supplypoolcontract.OrderTraceLegView{
						ID:                l.ID,
						ConnectionID:      l.ConnectionID,
						ConnectionName:    cName,
						SourceTitle:       src.UpstreamTitleSnapshot,
						Tier:              src.Tier,
						Quantity:          l.Quantity,
						ExpectedUnitCost:  l.ExpectedUnitCost.StringFixed(2),
						DownstreamOrderNo: l.DownstreamOrderNo,
						UpstreamOrderNo:   l.UpstreamOrderNo,
						UpstreamAmount:    l.UpstreamAmount.StringFixed(2),
						UpstreamCurrency:  l.UpstreamCurrency,
						Status:            l.Status,
						ErrorMessage:      l.ErrorMessage,
						UpdatedAt:         l.UpdatedAt.UTC().Format(time.RFC3339),
					})
				}
				view.Plans = append(view.Plans, supplypoolcontract.OrderTracePlanView{
					PlanID:            p.ID,
					LocalOrderID:      p.LocalOrderID,
					LocalOrderNo:      p.LocalOrderNo,
					LocalSKUID:        p.LocalSKUID,
					Status:            p.Status,
					TotalQuantity:     p.TotalQuantity,
					FulfilledQuantity: p.FulfilledQuantity,
					LocalAutoQuantity: p.LocalAutoQuantity,
					ManualQuantity:    p.ManualAppendQuantity,
					LocalSellTotal:    p.LocalSellTotal.StringFixed(2),
					ActualCostTotal:   p.ActualCostTotal.StringFixed(2),
					ShortageReason:    p.ShortageReason,
					DecisionSnapshot:  snap,
					Legs:              legViews,
				})
			}
		}
	}

	// 兼容传统 1:1 映射采购单
	if view.SupplyMode == "local" && b.db.Migrator().HasTable(&procurementdomain.Order{}) {
		var procs []procurementdomain.Order
		if err := b.db.Where("local_order_id IN ? AND deleted_at IS NULL", leafIDs).Order("id ASC").Find(&procs).Error; err == nil && len(procs) > 0 {
			view.SupplyMode = "mapping"
			for _, pr := range procs {
				supplyCost = supplyCost.Add(pr.UpstreamAmount.Decimal)
				cName := connNames[pr.ConnectionID]
				if cName == "" {
					cName = "#" + uintToStr(pr.ConnectionID)
				}
				view.Mappings = append(view.Mappings, supplypoolcontract.OrderTraceMappingView{
					ProcurementID:    pr.ID,
					ConnectionID:     pr.ConnectionID,
					ConnectionName:   cName,
					UpstreamOrderNo:  pr.UpstreamOrderNo,
					UpstreamAmount:   pr.UpstreamAmount.StringFixed(2),
					UpstreamCurrency: pr.UpstreamCurrency,
					LocalSellAmount:  pr.LocalSellAmount.StringFixed(2),
					Status:           pr.Status,
					ErrorMessage:     pr.ErrorMessage,
				})
			}
		}
	}

	if view.SupplyMode == "local" {
		snapCost := decimal.Zero
		hasConfirmedSnap := false
		if b.db.Migrator().HasTable(&supplypooldomain.OrderCostSnapshot{}) {
			var snaps []supplypooldomain.OrderCostSnapshot
			if err := b.db.Where("order_id IN ?", leafIDs).Find(&snaps).Error; err == nil {
				for _, sn := range snaps {
					if sn.OrderSource == supplypooldomain.OrderSourceAgentWeb && view.Downstream.SourceType == "retail" {
						view.Downstream.SourceType = "agent_web"
						if sn.AgentTierName != "" && view.Downstream.AgentTierName == "" {
							view.Downstream.AgentTierName = sn.AgentTierName
						}
					}
					if sn.CostConfirmed && sn.TotalCostAmount.Decimal.IsPositive() {
						snapCost = snapCost.Add(sn.TotalCostAmount.Decimal)
						hasConfirmedSnap = true
					}
				}
			}
		}
		if hasConfirmedSnap {
			supplyCost = snapCost.Round(2)
		} else {
			supplyCost = computeOrderItemsSnapshotCost(ord)
		}
	}

	paid := ord.TotalAmount.Decimal
	refunded := ord.RefundedAmount.Decimal
	netRev := paid.Sub(refunded)
	netProfit := netRev.Sub(feeTotal).Sub(supplyCost).Round(2)
	marginPct := "0.0"
	if netRev.IsPositive() {
		marginPct = netProfit.Div(netRev).Mul(decimal.NewFromInt(100)).StringFixed(1)
	}

	view.PaidAmount = paid.StringFixed(2)
	view.RefundedAmount = refunded.StringFixed(2)
	view.PaymentFeeAmount = feeTotal.StringFixed(2)
	view.ActualSupplyCost = supplyCost.StringFixed(2)
	view.NetProfit = netProfit.StringFixed(2)
	view.ProfitMarginPct = marginPct
	return view, nil
}

func computeOrderItemsSnapshotCost(ord orderdomain.Order) decimal.Decimal {
	total := decimal.Zero
	if len(ord.Children) > 0 {
		for _, ch := range ord.Children {
			for _, it := range ch.Items {
				total = total.Add(it.CostPrice.Decimal.Mul(decimal.NewFromInt(int64(it.Quantity))))
			}
		}
		return total.Round(2)
	}
	for _, it := range ord.Items {
		total = total.Add(it.CostPrice.Decimal.Mul(decimal.NewFromInt(int64(it.Quantity))))
	}
	return total.Round(2)
}

func extractOrderAgentTierSnapshot(ord orderdomain.Order) string {
	for _, it := range ord.Items {
		if v, ok := it.SKUSnapshotJSON["agent_tier_name"].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	for _, ch := range ord.Children {
		for _, it := range ch.Items {
			if v, ok := it.SKUSnapshotJSON["agent_tier_name"].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func extractOrderPricingSourceSnapshot(ord orderdomain.Order) string {
	for _, it := range ord.Items {
		if v, ok := it.SKUSnapshotJSON["agent_price_source"].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	for _, ch := range ord.Children {
		for _, it := range ch.Items {
			if v, ok := it.SKUSnapshotJSON["agent_price_source"].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func pickTierPrimaryName(m map[string]interface{}) string {
	for _, k := range []string{"zh-CN", "zh-TW", "en-US"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	for _, v := range m {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func uintToStr(v uint) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
