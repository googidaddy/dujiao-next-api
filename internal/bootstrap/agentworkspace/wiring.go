package agentworkspacewiring

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	downstreamcallbackdomain "github.com/dujiao-next/internal/modules/downstreamcallback/domain"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	supplypoolapp "github.com/dujiao-next/internal/modules/supplypool/application"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	supplypoolhttp "github.com/dujiao-next/internal/modules/supplypool/transport/http"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

// NewHandler 装配独立代理工作台 HTTP Handler，将源头模块依赖严格收口在 bootstrap 层。
func NewHandler(c *container.Container) *supplypoolhttp.AgentWorkspaceHandler {
	if c == nil || c.SupplyPoolService == nil {
		return nil
	}

	readWalletBalance := func(userID uint) decimal.Decimal {
		if c.WalletService == nil || userID == 0 {
			return decimal.Zero
		}
		acc, err := c.WalletService.GetAccount(userID)
		if err != nil || acc == nil {
			return decimal.Zero
		}
		return acc.Balance.Decimal.Round(2)
	}

	readSiteCurrency := func() string {
		if c.SettingService != nil {
			if cur, err := c.SettingService.GetSiteCurrency(constants.SiteCurrencyDefault); err == nil && strings.TrimSpace(cur) != "" {
				return cur
			}
		}
		return constants.SiteCurrencyDefault
	}

	buildUserPriceLookup := func(userID uint) func(productID, skuID uint, basePrice decimal.Decimal) (decimal.Decimal, bool) {
		if c.MemberLevelService == nil || userID == 0 {
			return nil
		}
		book, err := c.MemberLevelService.LoadUserPriceBook(userID)
		if err != nil || book == nil {
			return nil
		}
		return func(productID, skuID uint, basePrice decimal.Decimal) (decimal.Decimal, bool) {
			return book.Resolve(productID, skuID, basePrice)
		}
	}

	requireUnlockedAgent := func(userID uint) error {
		policyCfg, _ := c.SupplyPoolService.GetApiCredentialPolicy()
		if !policyCfg.AgentWorkspaceEnabled {
			return supplypoolhttp.ErrAgentWorkspaceDisabled
		}
		if c.ApiCredentialRepo == nil || userID == 0 {
			return supplypoolhttp.ErrAgentNotUnlocked
		}
		cred, err := c.ApiCredentialRepo.GetByUserID(userID)
		if err != nil || cred == nil || cred.Status != constants.ApiCredentialStatusApproved || !cred.IsActive {
			return supplypoolhttp.ErrAgentNotUnlocked
		}
		return nil
	}

	return supplypoolhttp.NewAgentWorkspaceHandler(supplypoolhttp.AgentWorkspaceDependencies{
		GetOverview: func(userID uint) (*supplypoolapp.AgentWorkspaceOverview, error) {
			return c.SupplyPoolService.BuildAgentWorkspaceOverview(
				userID,
				readWalletBalance(userID),
				readSiteCurrency(),
				buildUserPriceLookup(userID),
			)
		},
		ListBatches: func(userID uint, page, pageSize int, statusFilter string) ([]supplypoolcontract.AgentWorkspaceBatchSummary, int64, int, error) {
			if err := requireUnlockedAgent(userID); err != nil {
				return nil, 0, 0, err
			}
			return c.SupplyPoolService.ListAgentWorkspaceBatches(userID, page, pageSize, statusFilter)
		},
		GetBatchDetail: func(userID uint, orderNo string) (*supplypoolcontract.AgentWorkspaceBatchSummary, error) {
			if err := requireUnlockedAgent(userID); err != nil {
				return nil, err
			}
			return c.SupplyPoolService.GetAgentWorkspaceBatchDetail(userID, orderNo)
		},
		CheckBatchStatus: func(ctx context.Context, userID uint, orderNo string) ([]supplypoolapp.LocalCardStatusItem, error) {
			if err := requireUnlockedAgent(userID); err != nil {
				return nil, err
			}
			return c.SupplyPoolService.CheckAgentBatchLocalStatus(ctx, userID, orderNo)
		},
		ListRecharges: func(userID uint, page, pageSize int) ([]supplypoolcontract.AgentWorkspaceRechargeRow, int64, error) {
			if err := requireUnlockedAgent(userID); err != nil {
				return nil, 0, err
			}
			return c.SupplyPoolService.ListAgentWorkspaceRecharges(userID, page, pageSize)
		},
		ListTransactions: func(userID uint, page, pageSize int) ([]supplypoolcontract.AgentWorkspaceTxnRow, int64, error) {
			if err := requireUnlockedAgent(userID); err != nil {
				return nil, 0, err
			}
			return c.SupplyPoolService.ListAgentWorkspaceTransactions(userID, page, pageSize)
		},
		ExecutePurchase: func(ctx context.Context, input supplypoolhttp.AgentPurchaseInput) (*supplypoolhttp.AgentPurchaseResult, error) {
			policyCfg, _ := c.SupplyPoolService.GetApiCredentialPolicy()
			if !policyCfg.AgentWorkspaceEnabled {
				return nil, supplypoolhttp.ErrAgentWorkspaceDisabled
			}

			// 1. 严格校验代理资格：必须拥有已审批且激活的 ApiCredential
			cred, err := c.ApiCredentialRepo.GetByUserID(input.UserID)
			if err != nil || cred == nil || cred.Status != constants.ApiCredentialStatusApproved || !cred.IsActive {
				return nil, supplypoolhttp.ErrAgentNotUnlocked
			}

			// 2. 幂等重放检查（若同一 idempotency_key 已成功创建有效订单，直接返回原订单结果，不二次扣款）
			downstreamNo := "WEB-" + input.IdempotencyKey
			if c.DownstreamOrderRefRepo != nil {
				if existingRef, _ := c.DownstreamOrderRefRepo.GetByCredentialAndDownstreamNo(cred.ID, downstreamNo); existingRef != nil {
					if existingOrder, oErr := c.OrderService.GetOrderByUser(existingRef.OrderID, input.UserID); oErr == nil && existingOrder != nil && existingOrder.Status != constants.OrderStatusCanceled {
						detail, _ := c.SupplyPoolService.GetAgentWorkspaceBatchDetail(input.UserID, existingOrder.OrderNo)
						if detail != nil {
							return &supplypoolhttp.AgentPurchaseResult{
								OrderID:        detail.OrderID,
								OrderNo:        detail.OrderNo,
								DisplayName:    detail.DisplayName,
								Quantity:       detail.Quantity,
								UnitPrice:      detail.UnitPrice,
								TotalAmount:    detail.TotalAmount,
								Currency:       detail.Currency,
								WalletBalance:  readWalletBalance(input.UserID).StringFixed(2),
								Status:         detail.Status,
								StatusText:     detail.StatusText,
								RedemptionURL:  detail.RedemptionURL,
								DeliveredCount: detail.DeliveredCount,
								PureCodes:      detail.PureCodes,
							}, nil
						}
					}
				}
			}

			// 3. 校验目标商品与 SKU 已上架且在代理开放白名单内
			skuView, err := c.SupplyPoolBridge.GetSKUByID(input.SKUID)
			if err != nil || skuView == nil || !skuView.IsActive || !skuView.UpstreamEnabled {
				return nil, orderapp.ErrProductSKUInvalid
			}
			prodView, err := c.SupplyPoolBridge.GetProductWithSKUs(skuView.ProductID)
			if err != nil || prodView == nil || !prodView.IsActive || !prodView.UpstreamEnabled {
				return nil, orderapp.ErrProductNotAvailable
			}

			// 4. 计算代理阶梯结算单价（含成本底线防倒挂守卫）并前置强验钱包余额（防 0 余额建废单锁库）
			basePrice := skuView.PriceAmount.Decimal.Round(2)
			var uPrice decimal.Decimal
			var uHit bool
			if lookup := buildUserPriceLookup(input.UserID); lookup != nil {
				uPrice, uHit = lookup(prodView.ID, skuView.ID, basePrice)
			}
			unitPrice, tierID, tierName, _ := c.SupplyPoolService.ResolveAgentOrderPrice(
				input.UserID, cred.ID, prodView.ID, skuView.ID, basePrice, uPrice, uHit,
			)
			expectedTotal := unitPrice.Mul(decimal.NewFromInt(int64(input.Quantity))).Round(2)
			currentBal := readWalletBalance(input.UserID)
			if currentBal.LessThan(expectedTotal) {
				return nil, supplypoolhttp.ErrAgentInsufficientFund
			}

			// 5. 判断双轨库存策略：MTS 现货秒发 vs 0 锁卡 MTO 空置待采
			stockPolicy := supplypooldomain.NormalizeAgentStockPolicy(skuView.AgentStockPolicy)
			pooled, poolErr := c.SupplyPoolService.CheckOrderEligibility(ctx, skuView.ID, input.Quantity, unitPrice)

			availLocal := skuView.AutoStockAvailable
			unlimitedLocal := false
			if prodView.FulfillmentType == constants.FulfillmentTypeManual {
				if skuView.ManualStockTotal < 0 {
					unlimitedLocal = true
				} else {
					availLocal = int64(skuView.ManualStockTotal)
				}
			}

			canFulfillImmediately := false
			if pooled {
				canFulfillImmediately = (poolErr == nil)
			} else if unlimitedLocal || availLocal >= int64(input.Quantity) {
				canFulfillImmediately = true
			}

			skipAutoStockReserve := false
			if !canFulfillImmediately {
				if stockPolicy == supplypooldomain.AgentStockPolicyShowStrictCap {
					return nil, supplypoolhttp.ErrAgentStockInsufficient
				}
				// hide_allow_backorder: 超出当前可用库存 -> 0 锁卡 MTO 空置待采（保留现货给高毛利原价散客）
				skipAutoStockReserve = true
			}

			var manualForm map[string]jsonmap.JSON
			if input.ManualFormData != nil {
				manualForm = map[string]jsonmap.JSON{
					fmt.Sprintf("%d", prodView.ID): input.ManualFormData,
				}
			}

			// 6. 创建代理订单（物理隔离推广返利与零售优惠券）
			ord, err := c.OrderService.CreateOrder(orderapp.CreateOrderInput{
				UserID:                input.UserID,
				ApiCredentialID:       cred.ID,
				IsUpstreamAPIOrder:    true,
				IsAgentWorkspaceOrder: true,
				SkipAutoStockReserve:  skipAutoStockReserve,
				Items: []orderapp.CreateOrderItem{{
					ProductID:       prodView.ID,
					SKUID:           skuView.ID,
					Quantity:        input.Quantity,
					FulfillmentType: prodView.FulfillmentType,
				}},
				ClientIP:        input.ClientIP,
				ManualFormData:  manualForm,
				SkipRiskControl: true,
			})
			if err != nil {
				if errors.Is(err, walletcontract.ErrInsufficientBalance) {
					return nil, supplypoolhttp.ErrAgentInsufficientFund
				}
				if errors.Is(err, orderapp.ErrCardSecretInsufficient) || errors.Is(err, orderapp.ErrManualStockInsufficient) {
					return nil, supplypoolhttp.ErrAgentStockInsufficient
				}
				return nil, err
			}

			// 写入 downstream_order_refs 使幂等重放与后台代理经营大盘自动兼容网页代理单；写库失败必须 Fail-Closed 取消未付单退出，严防重试双扣
			if c.DownstreamOrderRefRepo != nil {
				ref := &downstreamcallbackdomain.OrderRef{
					OrderID:           ord.ID,
					ApiCredentialID:   cred.ID,
					DownstreamOrderNo: downstreamNo,
					CallbackURL:       "",
					CallbackStatus:    downstreamcallbackdomain.StatusPending,
				}
				if refErr := c.DownstreamOrderRefRepo.Create(ref); refErr != nil {
					logger.Errorw("agent_workspace_create_ref_failed", "order_id", ord.ID, "error", refErr)
					_, _ = c.OrderService.CancelOrder(ord.ID, input.UserID)
					return nil, fmt.Errorf("create idempotency ref failed: %w", refErr)
				}
			}

			// 7. 原子执行钱包余额全额扣款；若失败立即原地取消订单防止残留未支付单
			payRes, payErr := c.PaymentService.CreatePayment(paymentapp.CreatePaymentInput{
				OrderID:    ord.ID,
				UseBalance: true,
				ClientIP:   input.ClientIP,
				Context:    ctx,
			})
			if payErr != nil || payRes == nil || !payRes.OrderPaid {
				logger.Errorw("agent_workspace_wallet_pay_failed", "order_id", ord.ID, "error", payErr)
				_, _ = c.OrderService.CancelOrder(ord.ID, input.UserID)
				if errors.Is(payErr, walletcontract.ErrInsufficientBalance) {
					return nil, supplypoolhttp.ErrAgentInsufficientFund
				}
				return nil, fmt.Errorf("wallet payment failed: %w", payErr)
			}

			// 8. 若为本地现货自动发货单，立即同步尝试一次自动出卡，使代理无需等待异步队列即可秒提卡密
			if !skipAutoStockReserve && !pooled && prodView.FulfillmentType == constants.FulfillmentTypeAuto && c.FulfillmentService != nil {
				leaves := ord.Children
				if len(leaves) == 0 {
					_, _ = c.FulfillmentService.CreateAuto(ord.ID)
				} else {
					for _, lf := range leaves {
						_, _ = c.FulfillmentService.CreateAuto(lf.ID)
					}
				}
			}

			// 9. 记录代理订单外挂成本与渠道快照；若为 MTO 超额待采单，额外向站长发送醒目的大单直采 Telegram 提醒
			_ = c.SupplyPoolService.RecordAgentOrderSnapshot(ord.ID, supplypooldomain.OrderSourceAgentWeb, tierID, tierName, skipAutoStockReserve)

			displayName := strings.TrimSpace(skuView.AgentDisplayName)
			if displayName == "" {
				displayName = ord.OrderNo
			}
			if skipAutoStockReserve && c.NotificationService != nil {
				_ = c.NotificationService.Enqueue(notificationcontract.EnqueueInput{
					EventType: constants.NotificationEventExceptionAlert,
					BizType:   constants.NotificationBizTypeOrder,
					BizID:     ord.ID,
					Data: jsonmap.JSON{
						"order_no": ord.OrderNo,
						"error": fmt.Sprintf(
							"[代理工作台超额直采单] 单号 %s | %s ×%d | 已扣钱包 %s %s | 本地现货 %d 张未锁动，请直接备齐 %d 张卡密在后台整单发货",
							ord.OrderNo, displayName, input.Quantity, ord.TotalAmount.StringFixed(2), ord.Currency, availLocal, input.Quantity,
						),
					},
				})
			}

			detail, _ := c.SupplyPoolService.GetAgentWorkspaceBatchDetail(input.UserID, ord.OrderNo)
			newBal := readWalletBalance(input.UserID).StringFixed(2)
			if detail != nil {
				return &supplypoolhttp.AgentPurchaseResult{
					OrderID:        detail.OrderID,
					OrderNo:        detail.OrderNo,
					DisplayName:    detail.DisplayName,
					Quantity:       detail.Quantity,
					UnitPrice:      detail.UnitPrice,
					TotalAmount:    detail.TotalAmount,
					Currency:       detail.Currency,
					WalletBalance:  newBal,
					Status:         detail.Status,
					StatusText:     detail.StatusText,
					RedemptionURL:  detail.RedemptionURL,
					DeliveredCount: detail.DeliveredCount,
					PureCodes:      detail.PureCodes,
				}, nil
			}
			st := "processing"
			stText := "正在处理发货..."
			return &supplypoolhttp.AgentPurchaseResult{
				OrderID:       ord.ID,
				OrderNo:       ord.OrderNo,
				DisplayName:   displayName,
				Quantity:      input.Quantity,
				UnitPrice:     unitPrice.StringFixed(2),
				TotalAmount:   ord.TotalAmount.StringFixed(2),
				Currency:      ord.Currency,
				WalletBalance: newBal,
				Status:        st,
				StatusText:    stText,
				RedemptionURL: supplypooldomain.ResolveNeutralRedemptionURL(skuView.RedemptionURLOverride, policyCfg.DefaultRedemptionURL),
			}, nil
		},
	})
}
