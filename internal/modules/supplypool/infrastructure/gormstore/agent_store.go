package gormstore

import (
	"errors"
	"strings"
	"time"

	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"gorm.io/gorm"
)

func (s *Store) ListPlansByLocalOrderIDs(orderIDs []uint) ([]supplypooldomain.PoolPlan, error) {
	if len(orderIDs) == 0 {
		return nil, nil
	}
	var rows []supplypooldomain.PoolPlan
	err := s.db.Where("local_order_id IN ? AND deleted_at IS NULL", orderIDs).
		Preload("Legs", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("id ASC")
		}).
		Order("id ASC").
		Find(&rows).Error
	return rows, err
}

func (s *Store) ListAgentTiers(onlyActive bool) ([]supplypooldomain.AgentTier, error) {
	q := s.db.Where("deleted_at IS NULL")
	if onlyActive {
		q = q.Where("is_active = ?", true)
	}
	var rows []supplypooldomain.AgentTier
	err := q.Order("sort_order ASC, id ASC").Find(&rows).Error
	return rows, err
}

func (s *Store) GetAgentTierByID(id uint) (*supplypooldomain.AgentTier, error) {
	var row supplypooldomain.AgentTier
	err := s.db.Where("deleted_at IS NULL").First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) GetAgentTierBySlug(slug string) (*supplypooldomain.AgentTier, error) {
	var row supplypooldomain.AgentTier
	err := s.db.Where("slug = ? AND deleted_at IS NULL", strings.TrimSpace(slug)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) CreateAgentTier(tier *supplypooldomain.AgentTier) error {
	if tier == nil || strings.TrimSpace(tier.Slug) == "" {
		return supplypoolcontract.ErrInvalidInput
	}
	slug := strings.TrimSpace(tier.Slug)
	// 若存在同名已软删记录，先物理清理以释放唯一索引
	if err := s.db.Unscoped().Where("slug = ? AND deleted_at IS NOT NULL", slug).Delete(&supplypooldomain.AgentTier{}).Error; err != nil {
		return err
	}
	now := time.Now()
	tier.Slug = slug
	tier.CreatedAt = now
	tier.UpdatedAt = now
	tier.DeletedAt = nil
	return s.db.Create(tier).Error
}

func (s *Store) UpdateAgentTier(tier *supplypooldomain.AgentTier) error {
	if tier == nil || tier.ID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	slug := strings.TrimSpace(tier.Slug)
	if slug != "" {
		if err := s.db.Unscoped().Where("slug = ? AND id <> ? AND deleted_at IS NOT NULL", slug, tier.ID).Delete(&supplypooldomain.AgentTier{}).Error; err != nil {
			return err
		}
		tier.Slug = slug
	}
	tier.UpdatedAt = time.Now()
	return s.db.Model(&supplypooldomain.AgentTier{}).
		Where("id = ? AND deleted_at IS NULL", tier.ID).
		Select(
			"name_json",
			"slug",
			"sort_order",
			"spend_threshold",
			"recharge_threshold",
			"default_discount_rate",
			"is_active",
			"updated_at",
		).Updates(tier).Error
}

func (s *Store) DeleteAgentTier(id uint) error {
	now := time.Now()
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("agent_tier_id = ?", id).Delete(&supplypooldomain.AgentTierPrice{}).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable("api_credentials") {
			_ = tx.Table("api_credentials").Where("override_agent_tier_id = ?", id).Update("override_agent_tier_id", nil).Error
		}
		return tx.Model(&supplypooldomain.AgentTier{}).
			Where("id = ? AND deleted_at IS NULL", id).
			Updates(map[string]interface{}{"deleted_at": now, "updated_at": now}).Error
	})
}

func (s *Store) ListAgentTierPricesByProduct(productID uint) ([]supplypooldomain.AgentTierPrice, error) {
	if productID == 0 {
		return nil, nil
	}
	var rows []supplypooldomain.AgentTierPrice
	err := s.db.Where("product_id = ?", productID).Order("sku_id ASC, agent_tier_id ASC").Find(&rows).Error
	return rows, err
}

func (s *Store) ListAgentTierPricesBySKUIDs(skuIDs []uint) ([]supplypooldomain.AgentTierPrice, error) {
	if len(skuIDs) == 0 {
		return nil, nil
	}
	var rows []supplypooldomain.AgentTierPrice
	err := s.db.Where("sku_id IN ?", skuIDs).Find(&rows).Error
	return rows, err
}

func (s *Store) GetAgentTierPrice(tierID, skuID uint) (*supplypooldomain.AgentTierPrice, error) {
	if tierID == 0 || skuID == 0 {
		return nil, nil
	}
	var row supplypooldomain.AgentTierPrice
	err := s.db.Where("agent_tier_id = ? AND sku_id = ?", tierID, skuID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) BatchUpsertAgentTierPrices(items []supplypooldomain.AgentTierPrice) error {
	if len(items) == 0 {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		for i := range items {
			item := items[i]
			if item.AgentTierID == 0 || item.SKUID == 0 {
				continue
			}
			var existing supplypooldomain.AgentTierPrice
			err := tx.Where("agent_tier_id = ? AND sku_id = ?", item.AgentTierID, item.SKUID).First(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				item.CreatedAt = now
				item.UpdatedAt = now
				if cErr := tx.Create(&item).Error; cErr != nil {
					return cErr
				}
				continue
			}
			if err != nil {
				return err
			}
			item.ID = existing.ID
			item.UpdatedAt = now
			if uErr := tx.Model(&existing).Select(
				"product_id",
				"pricing_mode",
				"fixed_price",
				"markup_percent",
				"markup_fixed",
				"rounding_mode",
				"min_price",
				"computed_price",
				"updated_at",
			).Updates(&item).Error; uErr != nil {
				return uErr
			}
		}
		return nil
	})
}

func (s *Store) DeleteAgentTierPrice(tierID, skuID uint) error {
	return s.db.Where("agent_tier_id = ? AND sku_id = ?", tierID, skuID).Delete(&supplypooldomain.AgentTierPrice{}).Error
}

func (s *Store) DeleteAgentTierPricesByTier(tierID uint) error {
	return s.db.Where("agent_tier_id = ?", tierID).Delete(&supplypooldomain.AgentTierPrice{}).Error
}
