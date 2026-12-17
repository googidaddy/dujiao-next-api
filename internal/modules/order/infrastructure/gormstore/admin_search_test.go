package gormstore

import (
	"fmt"
	"testing"
	"time"

	ordercontract "github.com/dujiao-next/internal/modules/order/contract"

	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	usercontract "github.com/dujiao-next/internal/modules/identity/user/contract"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"

	externalidentitydomain "github.com/dujiao-next/internal/modules/identity/externalidentity/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupAdminSearchRepositoryTest(t *testing.T) (*userstore.Store, *Store, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:admin_search_repo_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&userdomain.User{}, &externalidentitydomain.Identity{}, &orderdomain.Order{}, &orderdomain.OrderItem{}, &fulfillmentdomain.Fulfillment{}); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	return userstore.New(db), New(db, "test-guest-credential-secret-with-32-bytes"), db
}

func TestUserRepositoryListSupportsOAuthKeyword(t *testing.T) {
	userRepo, _, db := setupAdminSearchRepositoryTest(t)

	user1 := userdomain.User{Email: "telegram_6059928735@login.local", PasswordHash: "hash", DisplayName: "TG Buyer", Status: "active"}
	user2 := userdomain.User{Email: "normal@example.com", PasswordHash: "hash", DisplayName: "Normal User", Status: "active"}
	if err := db.Create(&user1).Error; err != nil {
		t.Fatalf("create user1 failed: %v", err)
	}
	if err := db.Create(&user2).Error; err != nil {
		t.Fatalf("create user2 failed: %v", err)
	}
	if err := db.Create(&externalidentitydomain.Identity{
		UserID:         user1.ID,
		Provider:       "telegram",
		ProviderUserID: "6059928735",
		Username:       "tg_demo_user",
	}).Error; err != nil {
		t.Fatalf("create oauth identity failed: %v", err)
	}

	users, total, err := userRepo.List(usercontract.ListFilter{Page: 1, PageSize: 20, Keyword: "tg_demo_user"})
	if err != nil {
		t.Fatalf("list by username failed: %v", err)
	}
	if total != 1 || len(users) != 1 || users[0].ID != user1.ID {
		t.Fatalf("unexpected result by username: total=%d users=%+v", total, users)
	}

	users, total, err = userRepo.List(usercontract.ListFilter{Page: 1, PageSize: 20, Keyword: "6059928735"})
	if err != nil {
		t.Fatalf("list by provider user id failed: %v", err)
	}
	if total != 1 || len(users) != 1 || users[0].ID != user1.ID {
		t.Fatalf("unexpected result by provider user id: total=%d users=%+v", total, users)
	}

	users, total, err = userRepo.List(usercontract.ListFilter{Page: 1, PageSize: 20, UserID: user2.ID})
	if err != nil {
		t.Fatalf("list by user id failed: %v", err)
	}
	if total != 1 || len(users) != 1 || users[0].ID != user2.ID {
		t.Fatalf("unexpected result by user id: total=%d users=%+v", total, users)
	}
}

func TestOrderRepositoryListAdminSupportsUserKeyword(t *testing.T) {
	_, orderRepo, db := setupAdminSearchRepositoryTest(t)

	user := userdomain.User{Email: "telegram_6059928735@login.local", PasswordHash: "hash", DisplayName: "TG Buyer", Status: "active"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	if err := db.Create(&externalidentitydomain.Identity{
		UserID:         user.ID,
		Provider:       "telegram",
		ProviderUserID: "6059928735",
		Username:       "tg_demo_user",
	}).Error; err != nil {
		t.Fatalf("create oauth identity failed: %v", err)
	}

	order := orderdomain.Order{
		OrderNo:   "DJ-ORDER-TG-001",
		UserID:    user.ID,
		Status:    "paid",
		Currency:  "USD",
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}

	rows, total, err := orderRepo.ListAdmin(ordercontract.ListFilter{Page: 1, PageSize: 20, UserKeyword: "tg_demo_user"})
	if err != nil {
		t.Fatalf("list orders by oauth username failed: %v", err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ID != order.ID {
		t.Fatalf("unexpected result by oauth username: total=%d rows=%+v", total, rows)
	}

	rows, total, err = orderRepo.ListAdmin(ordercontract.ListFilter{Page: 1, PageSize: 20, UserKeyword: "6059928735"})
	if err != nil {
		t.Fatalf("list orders by provider user id failed: %v", err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ID != order.ID {
		t.Fatalf("unexpected result by provider user id: total=%d rows=%+v", total, rows)
	}
}

func TestResolveReceiverEmailByOrderIDSkipsReservedDomainsAndMachineAPIOrders(t *testing.T) {
	_, orderRepo, db := setupAdminSearchRepositoryTest(t)
	if err := db.Exec(`CREATE TABLE downstream_order_refs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		order_id INTEGER NOT NULL UNIQUE,
		api_credential_id INTEGER NOT NULL,
		downstream_order_no TEXT,
		callback_url TEXT
	)`).Error; err != nil {
		t.Fatalf("create downstream_order_refs failed: %v", err)
	}

	bridgeUser := userdomain.User{Email: "internal-sync-185101@system.local", PasswordHash: "hash", Status: "active"}
	agentUser := userdomain.User{Email: "real-agent@example.com", PasswordHash: "hash", Status: "active"}
	retailUser := userdomain.User{Email: "retail-buyer@example.com", PasswordHash: "hash", Status: "active"}
	for _, u := range []*userdomain.User{&bridgeUser, &agentUser, &retailUser} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("create user %s failed: %v", u.Email, err)
		}
	}

	now := time.Now().UTC()

	// 1. 内部共享主仓桥接账号（@system.local） -> 返回空收件人
	bridgeOrder := orderdomain.Order{OrderNo: "DJ-BR-1", UserID: bridgeUser.ID, Status: "paid", Currency: "CNY", CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&bridgeOrder).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := orderRepo.ResolveReceiverEmailByOrderID(bridgeOrder.ID); err != nil || got != "" {
		t.Fatalf("bridge order receiver want empty, got %q err=%v", got, err)
	}

	// 2. 外部真实邮箱代理经 POST /api/v1/upstream/orders 下单（父子单结构，子单标记 upstream_api_order=true） -> 返回空收件人
	apiParent := orderdomain.Order{OrderNo: "DJ-API-1", UserID: agentUser.ID, Status: "paid", Currency: "CNY", CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&apiParent).Error; err != nil {
		t.Fatal(err)
	}
	apiChild := orderdomain.Order{OrderNo: "DJ-API-1-01", ParentID: &apiParent.ID, UserID: agentUser.ID, Status: "paid", Currency: "CNY", CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&apiChild).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&orderdomain.OrderItem{
		OrderID:         apiChild.ID,
		ProductID:       1,
		SKUID:           1,
		TitleJSON:       jsonmap.JSON{"zh-CN": "Apple ID"},
		SKUSnapshotJSON: jsonmap.JSON{"upstream_api_order": true},
		Quantity:        1,
		FulfillmentType: "upstream",
		CreatedAt:       now,
		UpdatedAt:       now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := orderRepo.ResolveReceiverEmailByOrderID(apiParent.ID); err != nil || got != "" {
		t.Fatalf("machine API parent order receiver want empty, got %q err=%v", got, err)
	}
	if got, err := orderRepo.ResolveReceiverEmailByOrderID(apiChild.ID); err != nil || got != "" {
		t.Fatalf("machine API child order receiver want empty, got %q err=%v", got, err)
	}

	// 3. 存量历史机器 API 单（无快照键，但存在 downstream_order_refs 记录） -> 返回空收件人
	legacyAPI := orderdomain.Order{OrderNo: "DJ-LEGACY-API", UserID: agentUser.ID, Status: "delivered", Currency: "CNY", CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&legacyAPI).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO downstream_order_refs (order_id, api_credential_id, downstream_order_no, callback_url) VALUES (?, 1, 'DOWN-1001', 'https://shop.example/cb')`, legacyAPI.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := orderRepo.ResolveReceiverEmailByOrderID(legacyAPI.ID); err != nil || got != "" {
		t.Fatalf("legacy machine API order receiver want empty, got %q err=%v", got, err)
	}

	// 4. /agent 网页工作台下单（WEB-* 幂等引用 + agent_workspace_order=true） -> 保留正常发信
	webAgentOrder := orderdomain.Order{OrderNo: "DJ-WEB-AGENT", UserID: agentUser.ID, Status: "delivered", Currency: "CNY", CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&webAgentOrder).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO downstream_order_refs (order_id, api_credential_id, downstream_order_no, callback_url) VALUES (?, 1, 'WEB-idem-999', '')`, webAgentOrder.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := orderRepo.ResolveReceiverEmailByOrderID(webAgentOrder.ID); err != nil || got != agentUser.Email {
		t.Fatalf("agent workspace order receiver want %q, got %q err=%v", agentUser.Email, got, err)
	}

	// 5. 普通直客零售单 -> 正常返回收件邮箱
	retailOrder := orderdomain.Order{OrderNo: "DJ-RETAIL-1", UserID: retailUser.ID, Status: "paid", Currency: "CNY", CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&retailOrder).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := orderRepo.ResolveReceiverEmailByOrderID(retailOrder.ID); err != nil || got != retailUser.Email {
		t.Fatalf("retail order receiver want %q, got %q err=%v", retailUser.Email, got, err)
	}
}
