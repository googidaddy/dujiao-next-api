package gormstore

import (
	"errors"
	"time"

	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"gorm.io/gorm"
)

// ==================== 外挂人工交付 SKU 快捷发货配置 ====================

func (s *Store) GetManualDeliverySKUConfig(skuID uint) (*supplypooldomain.ManualDeliverySKUConfig, error) {
	if skuID == 0 || !s.db.Migrator().HasTable(&supplypooldomain.ManualDeliverySKUConfig{}) {
		return nil, nil
	}
	var row supplypooldomain.ManualDeliverySKUConfig
	err := s.db.Where("sku_id = ?", skuID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) ListManualDeliverySKUConfigs() ([]supplypooldomain.ManualDeliverySKUConfig, error) {
	if !s.db.Migrator().HasTable(&supplypooldomain.ManualDeliverySKUConfig{}) {
		return []supplypooldomain.ManualDeliverySKUConfig{}, nil
	}
	var rows []supplypooldomain.ManualDeliverySKUConfig
	if err := s.db.Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *Store) UpsertManualDeliverySKUConfig(cfg *supplypooldomain.ManualDeliverySKUConfig) error {
	if cfg == nil || cfg.SKUID == 0 || cfg.ProductID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	if err := supplypooldomain.NormalizeManualDeliveryConfig(cfg); err != nil {
		return err
	}
	now := time.Now()
	return s.db.Transaction(func(tx *gorm.DB) error {
		var existing supplypooldomain.ManualDeliverySKUConfig
		err := tx.Where("sku_id = ?", cfg.SKUID).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			cfg.CreatedAt = now
			cfg.UpdatedAt = now
			return tx.Create(cfg).Error
		}
		if err != nil {
			return err
		}
		cfg.ID = existing.ID
		cfg.CreatedAt = existing.CreatedAt
		cfg.UpdatedAt = now
		return tx.Model(&existing).Select(
			"product_id",
			"enabled",
			"prefix",
			"recharge_url",
			"payload_template",
			"updated_at",
		).Updates(cfg).Error
	})
}
