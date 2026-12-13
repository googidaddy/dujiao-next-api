package application

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dujiao-next/internal/constants"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// AgentTierThresholdStep 返回给前端等级说明弹窗的四档纯门槛结构（绝不写死任何商品进价）。
type AgentTierThresholdStep struct {
	ID                uint         `json:"id"`
	Name              jsonmap.JSON `json:"name"`
	Slug              string       `json:"slug"`
	SortOrder         int          `json:"sort_order"`
	SpendThreshold    string       `json:"spend_threshold"`
	RechargeThreshold string       `json:"recharge_threshold"`
	Reached           bool         `json:"reached"`
	IsCurrent         bool         `json:"is_current"`
}

type AgentAnnouncementView struct {
	Enabled  bool   `json:"enabled"`
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
	Version  int64  `json:"version"`
}

type AgentWorkspaceOverview struct {
	WorkspaceEnabled    bool                                            `json:"workspace_enabled"`
	Unlocked            bool                                            `json:"unlocked"`
	CredentialID        uint                                            `json:"credential_id,omitempty"`
	Threshold           string                                          `json:"threshold"`
	TotalSpent          string                                          `json:"total_spent"`
	TotalRecharged      string                                          `json:"total_recharged"`
	ProgressPct         int                                             `json:"progress_pct"`
	RemainingToUnlock   string                                          `json:"remaining_to_unlock"`
	Currency            string                                          `json:"currency"`
	WalletBalance       string                                          `json:"wallet_balance"`
	CurrentTier         *AgentTierThresholdStep                         `json:"current_tier,omitempty"`
	TierSteps           []AgentTierThresholdStep                        `json:"tier_steps"`
	NextTierProgressPct int                                             `json:"next_tier_progress_pct"`
	NextTierRemaining   string                                          `json:"next_tier_remaining,omitempty"`
	NextTierName        jsonmap.JSON                                    `json:"next_tier_name,omitempty"`
	Announcement        AgentAnnouncementView                           `json:"announcement"`
	StatusLookupEnabled bool                                            `json:"status_lookup_enabled"`
	ProcessingCount     int                                             `json:"processing_count"`
	Products            []supplypoolcontract.AgentWorkspaceSKUItem      `json:"products"`
	RecentBatches       []supplypoolcontract.AgentWorkspaceBatchSummary `json:"recent_batches"`
}

// LocalCardStatusItem 单张卡密在中心只读指纹查询返回的激活状态。
type LocalCardStatusItem struct {
	Code     string `json:"code"`
	CodeMask string `json:"code_mask"`
	Status   string `json:"status"` // unused | processing | used | failed | unknown
	Label    string `json:"label"`
}

var (
	batchStatusCacheMu sync.Mutex
	batchStatusCache   = make(map[string]cachedBatchStatus)
)

type cachedBatchStatus struct {
	expiresAt time.Time
	items     []LocalCardStatusItem
}

// IsCenterLocalStatusLookupConfigured 检查是否已通过环境变量注入 brecharge 内部只读状态网关凭据。
func IsCenterLocalStatusLookupConfigured() bool {
	baseURL := strings.TrimSpace(os.Getenv("BRECHARGE_GATEWAY_URL"))
	srcID := strings.TrimSpace(os.Getenv("BRECHARGE_SOURCE_ID"))
	secret := strings.TrimSpace(os.Getenv("BRECHARGE_SOURCE_SECRET"))
	return baseURL != "" && srcID != "" && secret != ""
}

// BuildAgentWorkspaceOverview 生成 `/agent` 工作台全量安全视图。
// 防泄价门禁：仅当用户已主动开通且激活 ApiCredential（credentialActive=true）且工作台开启时，才返回代理商品与专属拿货价；
// 否则 products 严格返回空数组 []，杜绝普通零售散客窥探批发底价。
func (s *Service) BuildAgentWorkspaceOverview(
	userID uint,
	walletBalance decimal.Decimal,
	currency string,
	userPriceLookup func(productID, skuID uint, basePrice decimal.Decimal) (decimal.Decimal, bool),
) (*AgentWorkspaceOverview, error) {
	if s == nil || s.repo == nil || s.catalog == nil || userID == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	if strings.TrimSpace(currency) == "" {
		currency = constants.SiteCurrencyDefault
	}
	policyCfg, _ := s.GetApiCredentialPolicy()
	threshold := policyCfg.MinSpendOrRecharge.Round(2)

	var buyerCtx *supplypoolcontract.AgentBuyerContext
	if s.trace != nil {
		buyerCtx, _ = s.trace.GetAgentBuyerContext(userID, 0)
	}
	if buyerCtx == nil {
		buyerCtx = &supplypoolcontract.AgentBuyerContext{UserID: userID}
	}

	bestProgress := buyerCtx.TotalSpent
	if buyerCtx.TotalRecharged.GreaterThan(bestProgress) {
		bestProgress = buyerCtx.TotalRecharged
	}
	unlockPct := 100
	remUnlock := decimal.Zero
	if threshold.IsPositive() {
		if bestProgress.LessThan(threshold) {
			remUnlock = threshold.Sub(bestProgress).Round(2)
			unlockPct = int(bestProgress.Mul(decimal.NewFromInt(100)).Div(threshold).IntPart())
			if unlockPct < 0 {
				unlockPct = 0
			}
			if unlockPct > 99 {
				unlockPct = 99
			}
		}
	}

	unlocked := policyCfg.AgentWorkspaceEnabled && buyerCtx.CredentialActive
	tiers, _ := s.repo.ListAgentTiers(true)
	sort.SliceStable(tiers, func(i, j int) bool {
		if tiers[i].SortOrder != tiers[j].SortOrder {
			return tiers[i].SortOrder < tiers[j].SortOrder
		}
		return tiers[i].ID < tiers[j].ID
	})

	var matchedTier *supplypooldomain.AgentTier
	if unlocked && len(tiers) > 0 {
		matchedTier = supplypooldomain.MatchHighestAgentTier(tiers, buyerCtx.TotalSpent, buyerCtx.TotalRecharged, buyerCtx.OverrideAgentTierID)
	}

	steps := make([]AgentTierThresholdStep, 0, len(tiers))
	var currentStep *AgentTierThresholdStep
	var nextTier *supplypooldomain.AgentTier
	for i := range tiers {
		t := tiers[i]
		reached := (t.SpendThreshold.Decimal.LessThanOrEqual(decimal.Zero) && t.RechargeThreshold.Decimal.LessThanOrEqual(decimal.Zero)) ||
			(t.SpendThreshold.Decimal.IsPositive() && buyerCtx.TotalSpent.GreaterThanOrEqual(t.SpendThreshold.Decimal)) ||
			(t.RechargeThreshold.Decimal.IsPositive() && buyerCtx.TotalRecharged.GreaterThanOrEqual(t.RechargeThreshold.Decimal))
		isCur := matchedTier != nil && matchedTier.ID == t.ID
		if isCur {
			reached = true
		}
		step := AgentTierThresholdStep{
			ID:                t.ID,
			Name:              t.NameJSON,
			Slug:              t.Slug,
			SortOrder:         t.SortOrder,
			SpendThreshold:    t.SpendThreshold.StringFixed(2),
			RechargeThreshold: t.RechargeThreshold.StringFixed(2),
			Reached:           reached,
			IsCurrent:         isCur,
		}
		steps = append(steps, step)
		if isCur {
			cp := step
			currentStep = &cp
			if i+1 < len(tiers) {
				nt := tiers[i+1]
				nextTier = &nt
			}
		}
	}
	if matchedTier == nil && len(tiers) > 0 {
		nt := tiers[0]
		nextTier = &nt
	}

	nextPct := 100
	nextRem := ""
	var nextName jsonmap.JSON
	if nextTier != nil {
		req := nextTier.SpendThreshold.Decimal
		if nextTier.RechargeThreshold.Decimal.IsPositive() && (req.LessThanOrEqual(decimal.Zero) || nextTier.RechargeThreshold.Decimal.LessThan(req)) {
			req = nextTier.RechargeThreshold.Decimal
		}
		nextName = nextTier.NameJSON
		if req.IsPositive() {
			if bestProgress.GreaterThanOrEqual(req) {
				nextPct = 100
				nextRem = "0.00"
			} else {
				nextRem = req.Sub(bestProgress).Round(2).StringFixed(2)
				nextPct = int(bestProgress.Mul(decimal.NewFromInt(100)).Div(req).IntPart())
				if nextPct < 0 {
					nextPct = 0
				}
			}
		}
	}

	out := &AgentWorkspaceOverview{
		WorkspaceEnabled:    policyCfg.AgentWorkspaceEnabled,
		Unlocked:            unlocked,
		CredentialID:        buyerCtx.CredentialID,
		Threshold:           threshold.StringFixed(2),
		TotalSpent:          buyerCtx.TotalSpent.StringFixed(2),
		TotalRecharged:      buyerCtx.TotalRecharged.StringFixed(2),
		ProgressPct:         unlockPct,
		RemainingToUnlock:   remUnlock.StringFixed(2),
		Currency:            currency,
		WalletBalance:       walletBalance.Round(2).StringFixed(2),
		CurrentTier:         currentStep,
		TierSteps:           steps,
		NextTierProgressPct: nextPct,
		NextTierRemaining:   nextRem,
		NextTierName:        nextName,
		StatusLookupEnabled: IsCenterLocalStatusLookupConfigured(),
		Products:            []supplypoolcontract.AgentWorkspaceSKUItem{},
		RecentBatches:       []supplypoolcontract.AgentWorkspaceBatchSummary{},
	}

	if unlocked && policyCfg.AnnouncementEnabled && strings.TrimSpace(policyCfg.AnnouncementMarkdown) != "" {
		out.Announcement = AgentAnnouncementView{
			Enabled:  true,
			Title:    policyCfg.AnnouncementTitle,
			Markdown: policyCfg.AnnouncementMarkdown,
			Version:  policyCfg.AnnouncementVersion,
		}
	}

	// 未开通代理资格时严禁输出任何代理商品列表、四档阶梯门槛或批发价格
	if !unlocked {
		out.CurrentTier = nil
		out.TierSteps = []AgentTierThresholdStep{}
		out.NextTierProgressPct = 0
		out.NextTierRemaining = ""
		out.NextTierName = nil
		out.StatusLookupEnabled = false
		return out, nil
	}

	openProds, prodCatMap, err := s.catalog.ListOpenProductsForAgentWorkspace()
	if err != nil {
		return nil, err
	}

	var allSKUIDs []uint
	for _, p := range openProds {
		for _, sku := range p.SKUs {
			allSKUIDs = append(allSKUIDs, sku.ID)
		}
	}

	// 批量预载当前命中等级的 SKU 定价与池化库存，消除 N+1
	tierPriceBySKU := make(map[uint]*supplypooldomain.AgentTierPrice)
	if matchedTier != nil && len(allSKUIDs) > 0 {
		if tpRows, tpErr := s.repo.ListAgentTierPricesBySKUIDs(allSKUIDs); tpErr == nil {
			for i := range tpRows {
				if tpRows[i].AgentTierID == matchedTier.ID {
					row := tpRows[i]
					tierPriceBySKU[row.SKUID] = &row
				}
			}
		}
	}

	unitPricesForStock := make(map[uint]decimal.Decimal, len(allSKUIDs))
	computedPriceBySKU := make(map[uint]decimal.Decimal, len(allSKUIDs))
	for _, p := range openProds {
		for _, sku := range p.SKUs {
			base := sku.PriceAmount.Decimal.Round(2)
			var uPrice decimal.Decimal
			var uHit bool
			if userPriceLookup != nil {
				uPrice, uHit = userPriceLookup(p.ID, sku.ID, base)
			}
			unitPrice, _, _ := supplypooldomain.ResolveAgentUnitPrice(base, matchedTier, tierPriceBySKU[sku.ID], uPrice, uHit)
			effCost := s.resolveSKUEffectiveCost(sku.ID)
			if supplypooldomain.IsBelowCostFloor(unitPrice, effCost) {
				floor := effCost.Round(2)
				if floor.GreaterThan(base) && base.IsPositive() {
					floor = base
				}
				unitPrice = floor
			}
			computedPriceBySKU[sku.ID] = unitPrice
			unitPricesForStock[sku.ID] = unitPrice
		}
	}

	poolStocks, _ := s.ResolveStockForAgent(allSKUIDs, unitPricesForStock)

	items := make([]supplypoolcontract.AgentWorkspaceSKUItem, 0, len(allSKUIDs))
	for idx, p := range openProds {
		for _, sku := range p.SKUs {
			unitPrice := computedPriceBySKU[sku.ID]
			if unitPrice.LessThanOrEqual(decimal.Zero) {
				continue
			}
			pol := supplypooldomain.NormalizeAgentStockPolicy(sku.AgentStockPolicy)
			displayName := strings.TrimSpace(sku.AgentDisplayName)
			if displayName == "" {
				pTitle := pickPrimaryLangText(p.TitleJSON)
				sSpec := pickPrimaryLangText(sku.SpecValuesJSON)
				if sSpec == "" && strings.TrimSpace(sku.SKUCode) != "" && !strings.EqualFold(strings.TrimSpace(sku.SKUCode), "DEFAULT") {
					sSpec = strings.TrimSpace(sku.SKUCode)
				}
				if sSpec != "" && sSpec != pTitle {
					displayName = pTitle + " · " + sSpec
				} else {
					displayName = pTitle
				}
			}

			avail := sku.AutoStockAvailable
			unlimited := false
			if p.FulfillmentType == constants.FulfillmentTypeManual {
				if sku.ManualStockTotal < 0 {
					unlimited = true
				} else {
					avail = int64(sku.ManualStockTotal)
				}
			}
			if ps, ok := poolStocks[sku.ID]; ok && ps.Pooled {
				avail = ps.Available
				unlimited = ps.Unlimited
			}

			var visibleStockPtr *int64
			inStock := true
			if pol == supplypooldomain.AgentStockPolicyShowStrictCap {
				if !unlimited {
					v := avail
					if v < 0 {
						v = 0
					}
					visibleStockPtr = &v
					inStock = v > 0
				}
			}
			// hide_allow_backorder: 物理不输出 VisibleStock，且始终允许下单（现货不足时自动走 0 锁卡 MTO 待配货直发）

			ft := p.FulfillmentType
			if ft == constants.FulfillmentTypeUpstream {
				ft = constants.FulfillmentTypeManual
			}
			items = append(items, supplypoolcontract.AgentWorkspaceSKUItem{
				ProductID:       p.ID,
				SKUID:           sku.ID,
				SKUCode:         sku.SKUCode,
				CategoryName:    prodCatMap[p.ID],
				DisplayName:     displayName,
				RetailTitle:     p.TitleJSON,
				SpecValues:      sku.SpecValuesJSON,
				RetailPrice:     sku.PriceAmount.StringFixed(2),
				AgentUnitPrice:  unitPrice.StringFixed(2),
				Currency:        currency,
				StockPolicy:     pol,
				VisibleStock:    visibleStockPtr,
				InStock:         inStock,
				FulfillmentType: ft,
				HasManualForm:   p.HasManualFormSchema,
				RedemptionURL:   supplypooldomain.ResolveNeutralRedemptionURL(sku.RedemptionURLOverride, policyCfg.DefaultRedemptionURL),
				SortOrder:       len(openProds) - idx,
			})
		}
	}

	recentBatches, _, procCnt, _ := s.catalog.ListAgentWorkspaceBatches(userID, 1, 8, "", false)
	out.Products = items
	out.RecentBatches = recentBatches
	out.ProcessingCount = procCnt
	return out, nil
}

func (s *Service) ListAgentWorkspaceBatches(userID uint, page, pageSize int, statusFilter string) ([]supplypoolcontract.AgentWorkspaceBatchSummary, int64, int, error) {
	if s == nil || s.catalog == nil || userID == 0 {
		return []supplypoolcontract.AgentWorkspaceBatchSummary{}, 0, 0, nil
	}
	return s.catalog.ListAgentWorkspaceBatches(userID, page, pageSize, statusFilter, false)
}

func (s *Service) GetAgentWorkspaceBatchDetail(userID uint, orderNo string) (*supplypoolcontract.AgentWorkspaceBatchSummary, error) {
	if s == nil || s.catalog == nil || userID == 0 {
		return nil, nil
	}
	return s.catalog.GetAgentWorkspaceBatchDetail(userID, orderNo)
}

func (s *Service) ListAgentWorkspaceRecharges(userID uint, page, pageSize int) ([]supplypoolcontract.AgentWorkspaceRechargeRow, int64, error) {
	if s == nil || s.catalog == nil || userID == 0 {
		return []supplypoolcontract.AgentWorkspaceRechargeRow{}, 0, nil
	}
	return s.catalog.ListAgentWorkspaceRecharges(userID, page, pageSize)
}

func (s *Service) ListAgentWorkspaceTransactions(userID uint, page, pageSize int) ([]supplypoolcontract.AgentWorkspaceTxnRow, int64, error) {
	if s == nil || s.catalog == nil || userID == 0 {
		return []supplypoolcontract.AgentWorkspaceTxnRow{}, 0, nil
	}
	return s.catalog.ListAgentWorkspaceTransactions(userID, page, pageSize)
}

func (s *Service) DeliverMTOOrderWithCost(orderID uint, adminID uint, rawPayload string, unitCost *decimal.Decimal) error {
	if s == nil || s.catalog == nil {
		return supplypoolcontract.ErrInvalidInput
	}
	return s.catalog.DeliverMTOOrderWithCost(orderID, adminID, rawPayload, unitCost)
}

func (s *Service) SaveCardBatchCost(batchID uint, unitCost decimal.Decimal, confirmed bool) (int, error) {
	if s == nil || s.catalog == nil {
		return 0, supplypoolcontract.ErrInvalidInput
	}
	return s.catalog.RecalculateSnapshotsForBatch(batchID, unitCost, confirmed)
}

func (s *Service) GetOrderCostOverride(orderID uint) (*supplypoolcontract.OrderCostOverrideView, error) {
	if s == nil || s.catalog == nil || orderID == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	return s.catalog.GetOrderCostOverrideView(orderID)
}

func (s *Service) OverrideOrderCost(orderID uint, totalCost decimal.Decimal, note string, clearOverride bool) (*supplypoolcontract.OrderCostOverrideView, error) {
	if s == nil || s.catalog == nil || orderID == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	return s.catalog.OverrideOrderCost(orderID, totalCost, note, clearOverride)
}

func (s *Service) ListCardBatchCosts(batchIDs []uint) (map[uint]supplypooldomain.CardBatchCost, error) {
	if s == nil || s.repo == nil {
		return map[uint]supplypooldomain.CardBatchCost{}, nil
	}
	return s.repo.ListCardBatchCosts(batchIDs)
}

func (s *Service) RecordAgentOrderSnapshot(orderID uint, orderSource string, tierID uint, tierName string, backorderPending bool) error {
	if s == nil || s.catalog == nil {
		return nil
	}
	return s.catalog.RecordOrderCostFromFulfillment(orderID, orderSource, tierID, tierName, backorderPending)
}

// CheckAgentBatchLocalStatus 严格校验订单归属当前代理后，向 brecharge 发起纯本地指纹激活状态查询（零外部上游请求 + 30s 批次冷却缓存）。
func (s *Service) CheckAgentBatchLocalStatus(ctx context.Context, userID uint, orderNo string) ([]LocalCardStatusItem, error) {
	if s == nil || s.catalog == nil || userID == 0 || strings.TrimSpace(orderNo) == "" {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	if !IsCenterLocalStatusLookupConfigured() {
		return []LocalCardStatusItem{}, nil
	}

	batch, err := s.catalog.GetAgentWorkspaceBatchDetail(userID, orderNo)
	if err != nil {
		return nil, err
	}
	if batch == nil {
		return nil, fmt.Errorf("batch not found")
	}
	if len(batch.PureCodes) == 0 {
		return []LocalCardStatusItem{}, nil
	}

	codes := batch.PureCodes
	if len(codes) > 200 {
		codes = codes[:200]
	}

	cacheKey := fmt.Sprintf("%d:%s:%d", userID, batch.OrderNo, len(codes))
	now := time.Now()
	batchStatusCacheMu.Lock()
	if hit, ok := batchStatusCache[cacheKey]; ok && now.Before(hit.expiresAt) {
		items := make([]LocalCardStatusItem, len(hit.items))
		copy(items, hit.items)
		batchStatusCacheMu.Unlock()
		return items, nil
	}
	batchStatusCacheMu.Unlock()

	items, err := queryBrechargeLocalStatus(ctx, codes)
	if err != nil {
		return nil, err
	}

	batchStatusCacheMu.Lock()
	// 顺手清理过期缓存，防止内存无界增长；极端突发下仍超硬上限时整体清空保底
	if len(batchStatusCache) > 500 {
		for k, v := range batchStatusCache {
			if now.After(v.expiresAt) {
				delete(batchStatusCache, k)
			}
		}
		if len(batchStatusCache) > 500 {
			batchStatusCache = make(map[string]cachedBatchStatus, 64)
		}
	}
	batchStatusCache[cacheKey] = cachedBatchStatus{
		expiresAt: now.Add(30 * time.Second),
		items:     items,
	}
	batchStatusCacheMu.Unlock()

	return items, nil
}

func maskCodeForAgent(code string) string {
	trimmed := strings.TrimSpace(code)
	runes := []rune(trimmed)
	if len(runes) <= 8 {
		return trimmed
	}
	return string(runes[:4]) + "••••" + string(runes[len(runes)-4:])
}

func queryBrechargeLocalStatus(ctx context.Context, codes []string) ([]LocalCardStatusItem, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("BRECHARGE_GATEWAY_URL")), "/")
	srcID := strings.TrimSpace(os.Getenv("BRECHARGE_SOURCE_ID"))
	keyID := strings.TrimSpace(os.Getenv("BRECHARGE_KEY_ID"))
	if keyID == "" {
		keyID = "v1"
	}
	secret := strings.TrimSpace(os.Getenv("BRECHARGE_SOURCE_SECRET"))
	if baseURL == "" || srcID == "" || secret == "" {
		return []LocalCardStatusItem{}, nil
	}

	keyBytes, decErr := base64.StdEncoding.DecodeString(secret)
	if decErr != nil || len(keyBytes) != 32 {
		keyBytes = []byte(secret)
	}

	const path = "/internal/v1/gateway/status-local"
	bodyBytes, err := json.Marshal(map[string]interface{}{"cdks": codes})
	if err != nil {
		return nil, err
	}

	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	nonce := strings.ReplaceAll(uuid.NewString(), "-", "")
	bodyDigest := sha256.Sum256(bodyBytes)
	canonical := strings.Join([]string{ts, nonce, http.MethodPost, path, hex.EncodeToString(bodyDigest[:])}, "\n")
	mac := hmac.New(sha256.New, keyBytes)
	mac.Write([]byte(canonical))
	sig := hex.EncodeToString(mac.Sum(nil))

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, baseURL+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-brecharge-source", srcID)
	req.Header.Set("x-brecharge-key", keyID)
	req.Header.Set("x-brecharge-time", ts)
	req.Header.Set("x-brecharge-nonce", nonce)
	req.Header.Set("x-brecharge-signature", sig)

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("status gateway unreachable")
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status gateway returned %d", resp.StatusCode)
	}

	var parsed struct {
		OK   bool `json:"ok"`
		Data struct {
			Items []struct {
				Code   string `json:"code"`
				Status string `json:"status"`
				Label  string `json:"label"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil || !parsed.OK {
		return nil, fmt.Errorf("invalid status gateway response")
	}

	out := make([]LocalCardStatusItem, 0, len(codes))
	for i, code := range codes {
		st := "unused"
		lbl := "未激活"
		if i < len(parsed.Data.Items) {
			switch parsed.Data.Items[i].Status {
			case "used":
				st = "used"
				lbl = "已激活"
			case "processing":
				st = "processing"
				lbl = "充值中"
			case "failed":
				st = "failed"
				lbl = "异常"
			}
		}
		out = append(out, LocalCardStatusItem{
			Code:     code,
			CodeMask: maskCodeForAgent(code),
			Status:   st,
			Label:    lbl,
		})
	}
	return out, nil
}
