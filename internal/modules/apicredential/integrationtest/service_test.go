package integrationtest

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	apicredentialapp "github.com/dujiao-next/internal/modules/apicredential/application"
	apicredentialcontract "github.com/dujiao-next/internal/modules/apicredential/contract"
	apicredentialdomain "github.com/dujiao-next/internal/modules/apicredential/domain"
	apicredentialgormstore "github.com/dujiao-next/internal/modules/apicredential/infrastructure/gormstore"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupApiCredentialServiceTest(t *testing.T) (*apicredentialapp.Service, apicredentialcontract.Repository, *gorm.DB) {
	t.Helper()

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&apicredentialdomain.ApiCredential{}); err != nil {
		t.Fatalf("auto migrate api credential failed: %v", err)
	}

	repo := apicredentialgormstore.New(db)
	return apicredentialapp.NewService(repo), repo, db
}

func TestApiCredentialServiceApplyAutoApprovesWhenEligible(t *testing.T) {
	svc, repo, _ := setupApiCredentialServiceTest(t)

	cred, err := svc.Apply(1001)
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if cred == nil {
		t.Fatal("expected credential, got nil")
	}
	if cred.Status != constants.ApiCredentialStatusApproved || !cred.IsActive {
		t.Fatalf("expected auto-approved active credential, got status=%s active=%v", cred.Status, cred.IsActive)
	}
	if cred.ApiKey == "" || cred.ApiSecret == "" {
		t.Fatalf("expected generated api_key and api_secret, got key=%q secretLen=%d", cred.ApiKey, len(cred.ApiSecret))
	}
	if cred.ApprovedAt == nil {
		t.Fatal("expected approved_at timestamp set")
	}
	if cred.UserID != 1001 {
		t.Fatalf("expected user id 1001, got %d", cred.UserID)
	}

	stored, err := repo.GetByUserID(1001)
	if err != nil || stored == nil {
		t.Fatalf("get by user id failed: stored=%v err=%v", stored, err)
	}
}

func TestApiCredentialServiceApplyRestoresDeletedAndAutoApproves(t *testing.T) {
	svc, repo, _ := setupApiCredentialServiceTest(t)
	now := time.Now()

	cred := &apicredentialdomain.ApiCredential{
		UserID:       1002,
		ApiKey:       "legacy-key",
		ApiSecret:    "legacy-secret",
		Status:       constants.ApiCredentialStatusApproved,
		RejectReason: "legacy reason",
		ApprovedAt:   &now,
		LastUsedAt:   &now,
		IsActive:     true,
		IPWhitelist:  []string{"198.51.100.1"},
	}
	if err := repo.Create(cred); err != nil {
		t.Fatalf("create credential failed: %v", err)
	}
	if err := repo.Delete(cred.ID); err != nil {
		t.Fatalf("delete credential failed: %v", err)
	}

	reapplied, err := svc.Apply(1002)
	if err != nil {
		t.Fatalf("reapply failed: %v", err)
	}
	if reapplied.ID != cred.ID {
		t.Fatalf("expected to reuse credential id %d, got %d", cred.ID, reapplied.ID)
	}
	if reapplied.Status != constants.ApiCredentialStatusApproved || !reapplied.IsActive {
		t.Fatalf("expected status approved and active, got %s / %v", reapplied.Status, reapplied.IsActive)
	}
	if reapplied.ApiKey == "" || reapplied.ApiKey == "legacy-key" {
		t.Fatalf("expected new api key, got %q", reapplied.ApiKey)
	}
	if reapplied.ApiSecret == "" || reapplied.ApiSecret == "legacy-secret" {
		t.Fatal("expected fresh api secret generated")
	}
	if reapplied.RejectReason != "" || reapplied.LastUsedAt != nil {
		t.Fatal("expected reject_reason and last_used_at cleared")
	}
	if len(reapplied.IPWhitelist) != 0 {
		t.Fatalf("expected ip_whitelist reset on restore, got %v", reapplied.IPWhitelist)
	}
	if reapplied.DeletedAt != nil {
		t.Fatal("expected deleted_at cleared")
	}
}

func TestApiCredentialServiceApplyUpgradesPendingAndRejected(t *testing.T) {
	for _, st := range []string{constants.ApiCredentialStatusPendingReview, constants.ApiCredentialStatusRejected} {
		t.Run(st, func(t *testing.T) {
			svc, repo, _ := setupApiCredentialServiceTest(t)
			cred := &apicredentialdomain.ApiCredential{
				UserID:       1003,
				ApiKey:       "old-key",
				Status:       st,
				RejectReason: "legacy",
				IsActive:     false,
			}
			if err := repo.Create(cred); err != nil {
				t.Fatalf("create credential failed: %v", err)
			}

			upgraded, err := svc.Apply(1003)
			if err != nil {
				t.Fatalf("apply failed: %v", err)
			}
			if upgraded.Status != constants.ApiCredentialStatusApproved || !upgraded.IsActive {
				t.Fatalf("expected approved & active, got %s / %v", upgraded.Status, upgraded.IsActive)
			}
			if upgraded.ApiKey == "" || upgraded.ApiKey == "old-key" || upgraded.ApiSecret == "" {
				t.Fatal("expected fresh api_key and api_secret")
			}
		})
	}
}

func TestApiCredentialServiceApplyBlocksApprovedAndDisabled(t *testing.T) {
	cases := []struct {
		name   string
		userID uint
		status string
	}{
		{name: "approved", userID: 1005, status: constants.ApiCredentialStatusApproved},
		{name: "disabled", userID: 1006, status: constants.ApiCredentialStatusDisabled},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, _ := setupApiCredentialServiceTest(t)
			cred := &apicredentialdomain.ApiCredential{
				UserID: tc.userID,
				Status: tc.status,
			}
			if err := repo.Create(cred); err != nil {
				t.Fatalf("create credential failed: %v", err)
			}

			_, err := svc.Apply(tc.userID)
			if !errors.Is(err, apicredentialcontract.ErrExists) {
				t.Fatalf("expected ErrExists, got %v", err)
			}
		})
	}
}

func TestApiCredentialGrantByAdminPreservesLiveKeyOnTierChange(t *testing.T) {
	svc, _, _ := setupApiCredentialServiceTest(t)
	tierID := uint(2)

	granted, err := svc.GrantByAdmin(3001, "", &tierID, []string{"198.51.100.42"})
	if err != nil {
		t.Fatalf("grant failed: %v", err)
	}
	if granted.Status != constants.ApiCredentialStatusApproved || !granted.IsActive {
		t.Fatalf("expected approved active, got %+v", granted)
	}
	if granted.OverrideAgentTierID == nil || *granted.OverrideAgentTierID != 2 {
		t.Fatalf("expected tier 2 locked, got %v", granted.OverrideAgentTierID)
	}
	origKey := granted.ApiKey

	newTier := uint(3)
	updated, err := svc.GrantByAdmin(3001, "", &newTier, nil)
	if err != nil {
		t.Fatalf("second grant update failed: %v", err)
	}
	if updated.ApiKey != origKey {
		t.Fatalf("expected existing api_key preserved (%s), got %s", origKey, updated.ApiKey)
	}
	if updated.OverrideAgentTierID == nil || *updated.OverrideAgentTierID != 3 {
		t.Fatalf("expected tier updated to 3, got %v", updated.OverrideAgentTierID)
	}
	if len(updated.IPWhitelist) != 1 || updated.IPWhitelist[0] != "198.51.100.42" {
		t.Fatalf("expected existing ip_whitelist preserved when empty slice passed, got %v", updated.IPWhitelist)
	}
}

func TestApiCredentialPublicIPWhitelistValidationAndPersistence(t *testing.T) {
	svc, repo, _ := setupApiCredentialServiceTest(t)

	pending := &apicredentialdomain.ApiCredential{
		UserID: 2000,
		ApiKey: "pending-key",
		Status: constants.ApiCredentialStatusPendingReview,
	}
	if err := repo.Create(pending); err != nil {
		t.Fatalf("create pending failed: %v", err)
	}
	if _, err := svc.SetIPWhitelistByUserID(2000, []string{"198.51.100.42"}); !errors.Is(err, apicredentialcontract.ErrNotApproved) {
		t.Fatalf("expected ErrNotApproved on pending credential, got %v", err)
	}

	approved, err := svc.Apply(2001)
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if len(approved.IPWhitelist) != 0 {
		t.Fatalf("expected empty default whitelist, got %v", approved.IPWhitelist)
	}
	if apicredentialcontract.AllowsPublicIP(approved.IPWhitelist, "198.51.100.42") {
		t.Fatal("empty whitelist must fail closed")
	}

	invalidRules := [][]string{
		{"0.0.0.0/0"},
		{"::/0"},
		{"*"},
		{"127.0.0.1"},
		{"::1"},
		{"10.0.0.1"},
		{"172.16.5.4"},
		{"192.168.1.1"},
		{"100.64.0.1"},
		{"198.51.0.0/16"},
		{"2001:db8::/32"},
	}
	for _, rules := range invalidRules {
		if _, err := svc.SetIPWhitelistByUserID(2001, rules); !errors.Is(err, apicredentialcontract.ErrInvalidIPWhitelist) {
			t.Fatalf("expected ErrInvalidIPWhitelist for %v, got %v", rules, err)
		}
	}

	saved, err := svc.SetIPWhitelistByUserID(2001, []string{
		" 198.51.100.42, 203.0.113.99/24\n198.51.100.42 ",
		"2001:db8:abcd::/48",
	})
	if err != nil {
		t.Fatalf("set whitelist failed: %v", err)
	}
	want := []string{"198.51.100.42", "203.0.113.0/24", "2001:db8:abcd::/48"}
	if fmt.Sprint(saved) != fmt.Sprint(want) {
		t.Fatalf("saved=%v want=%v", saved, want)
	}

	persisted, err := repo.GetByID(approved.ID)
	if err != nil || persisted == nil {
		t.Fatalf("get persisted failed: %v", err)
	}
	if fmt.Sprint(persisted.IPWhitelist) != fmt.Sprint(want) {
		t.Fatalf("persisted=%v want=%v", persisted.IPWhitelist, want)
	}
	if !apicredentialcontract.AllowsPublicIP(persisted.IPWhitelist, "198.51.100.42") {
		t.Fatal("expected exact IPv4 match")
	}
	if !apicredentialcontract.AllowsPublicIP(persisted.IPWhitelist, "203.0.113.200") {
		t.Fatal("expected /24 CIDR match")
	}
	if !apicredentialcontract.AllowsPublicIP(persisted.IPWhitelist, "2001:db8:abcd::1") {
		t.Fatal("expected IPv6 /48 match")
	}
	if apicredentialcontract.AllowsPublicIP(persisted.IPWhitelist, "198.51.100.43") {
		t.Fatal("unexpected non-whitelisted IP match")
	}
}
