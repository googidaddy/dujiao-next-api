package gormstore

import (
	"errors"
	"strings"
	"time"

	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/shared/money"
	"gorm.io/gorm"
)

type Store struct {
	db *gorm.DB
}

var _ supplypoolcontract.Repository = (*Store)(nil)

func New(db *gorm.DB) *Store {
	return &Store{db: db}
}

func (s *Store) GetPoolSKUByID(id uint) (*supplypooldomain.PoolSKU, error) {
	var row supplypooldomain.PoolSKU
	err := s.db.Where("deleted_at IS NULL").Preload("Sources", "deleted_at IS NULL").First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) GetPoolSKUByLocalSKUID(localSKUID uint) (*supplypooldomain.PoolSKU, error) {
	var row supplypooldomain.PoolSKU
	err := s.db.Where("local_sku_id = ? AND deleted_at IS NULL", localSKUID).
		Preload("Sources", "deleted_at IS NULL").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) ListPoolSKUsByProductID(productID uint) ([]supplypooldomain.PoolSKU, error) {
	var rows []supplypooldomain.PoolSKU
	err := s.db.Where("local_product_id = ? AND deleted_at IS NULL", productID).
		Preload("Sources", "deleted_at IS NULL").
		Order("id ASC").
		Find(&rows).Error
	return rows, err
}

func (s *Store) ListPoolSKUsByLocalSKUIDs(localSKUIDs []uint) ([]supplypooldomain.PoolSKU, error) {
	if len(localSKUIDs) == 0 {
		return nil, nil
	}
	var rows []supplypooldomain.PoolSKU
	err := s.db.Where("local_sku_id IN ? AND deleted_at IS NULL", localSKUIDs).
		Preload("Sources", "deleted_at IS NULL").
		Find(&rows).Error
	return rows, err
}

func (s *Store) ListAllEnabledPoolSKUs() ([]supplypooldomain.PoolSKU, error) {
	var rows []supplypooldomain.PoolSKU
	err := s.db.Where("enabled = ? AND deleted_at IS NULL", true).
		Preload("Sources", "deleted_at IS NULL").
		Find(&rows).Error
	return rows, err
}

func (s *Store) UpsertPoolSKU(sku *supplypooldomain.PoolSKU) error {
	if sku == nil || sku.LocalSKUID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	var existing supplypooldomain.PoolSKU
	err := s.db.Where("local_sku_id = ?", sku.LocalSKUID).First(&existing).Error
	now := time.Now()
	if errors.Is(err, gorm.ErrRecordNotFound) {
		sku.CreatedAt = now
		sku.UpdatedAt = now
		sku.DeletedAt = nil
		return s.db.Create(sku).Error
	}
	if err != nil {
		return err
	}
	sku.ID = existing.ID
	sku.CreatedAt = existing.CreatedAt
	sku.UpdatedAt = now
	sku.DeletedAt = nil
	return s.db.Model(&existing).Select(
		"local_product_id",
		"enabled",
		"prefer_local_auto_stock",
		"pricing_enabled",
		"markup_percent",
		"markup_fixed",
		"rounding_mode",
		"min_price",
		"min_unit_profit",
		"agent_stock_ratio",
		"anchor_source_id",
		"updated_at",
		"deleted_at",
	).Updates(sku).Error
}

func (s *Store) GetSourceByID(id uint) (*supplypooldomain.PoolSource, error) {
	var row supplypooldomain.PoolSource
	err := s.db.Where("deleted_at IS NULL").First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) ListSourcesByPoolSKUID(poolSKUID uint) ([]supplypooldomain.PoolSource, error) {
	var rows []supplypooldomain.PoolSource
	err := s.db.Where("pool_sku_id = ? AND deleted_at IS NULL", poolSKUID).
		Order("tier ASC, effective_cost ASC, id ASC").
		Find(&rows).Error
	return rows, err
}

func (s *Store) ListSourcesByLocalSKUID(localSKUID uint) ([]supplypooldomain.PoolSource, error) {
	var rows []supplypooldomain.PoolSource
	err := s.db.Where("local_sku_id = ? AND deleted_at IS NULL", localSKUID).
		Order("tier ASC, effective_cost ASC, id ASC").
		Find(&rows).Error
	return rows, err
}

func (s *Store) ListSourcesByLocalSKUIDs(localSKUIDs []uint) ([]supplypooldomain.PoolSource, error) {
	if len(localSKUIDs) == 0 {
		return nil, nil
	}
	var rows []supplypooldomain.PoolSource
	err := s.db.Where("local_sku_id IN ? AND deleted_at IS NULL", localSKUIDs).
		Order("tier ASC, effective_cost ASC, id ASC").
		Find(&rows).Error
	return rows, err
}

func (s *Store) ListAllActiveSources() ([]supplypooldomain.PoolSource, error) {
	var rows []supplypooldomain.PoolSource
	err := s.db.Where("deleted_at IS NULL").Find(&rows).Error
	return rows, err
}

func (s *Store) CreateSource(source *supplypooldomain.PoolSource) error {
	if source == nil || source.LocalSKUID == 0 || source.ConnectionID == 0 || source.UpstreamSKUID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	var existing supplypooldomain.PoolSource
	err := s.db.Where(
		"local_sku_id = ? AND connection_id = ? AND upstream_sku_id = ? AND deleted_at IS NULL",
		source.LocalSKUID, source.ConnectionID, source.UpstreamSKUID,
	).First(&existing).Error
	if err == nil {
		return supplypoolcontract.ErrSourceDuplicate
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	now := time.Now()
	source.CreatedAt = now
	source.UpdatedAt = now
	return s.db.Create(source).Error
}

func (s *Store) UpdateSource(source *supplypooldomain.PoolSource) error {
	if source == nil || source.ID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	source.UpdatedAt = time.Now()
	return s.db.Model(&supplypooldomain.PoolSource{}).
		Where("id = ? AND deleted_at IS NULL", source.ID).
		Select(
			"upstream_title_snapshot",
			"upstream_fulfillment_type",
			"tier",
			"enabled",
			"upstream_price",
			"effective_cost",
			"upstream_stock",
			"upstream_status",
			"circuit_until",
			"last_error",
			"stock_synced_at",
			"updated_at",
		).Updates(source).Error
}

func (s *Store) DeleteSource(id uint) error {
	now := time.Now()
	return s.db.Model(&supplypooldomain.PoolSource{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(map[string]interface{}{"deleted_at": now, "updated_at": now}).Error
}

func (s *Store) SetConnectionCircuit(connectionID uint, until time.Time, errMsg string) error {
	now := time.Now()
	if len(errMsg) > 480 {
		errMsg = errMsg[:480]
	}
	return s.db.Model(&supplypooldomain.PoolSource{}).
		Where("connection_id = ? AND deleted_at IS NULL", connectionID).
		Updates(map[string]interface{}{
			"circuit_until": until,
			"last_error":    errMsg,
			"updated_at":    now,
		}).Error
}

func (s *Store) GetPlanByID(id uint) (*supplypooldomain.PoolPlan, error) {
	var row supplypooldomain.PoolPlan
	err := s.db.Where("deleted_at IS NULL").
		Preload("Legs", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("id ASC")
		}).
		First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) GetPlanByLocalOrderID(localOrderID uint) (*supplypooldomain.PoolPlan, error) {
	var row supplypooldomain.PoolPlan
	err := s.db.Where("local_order_id = ? AND deleted_at IS NULL", localOrderID).
		Preload("Legs", func(db *gorm.DB) *gorm.DB {
			return db.Where("deleted_at IS NULL").Order("id ASC")
		}).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) ListPlans(filter supplypoolcontract.PlanListFilter) ([]supplypooldomain.PoolPlan, int64, error) {
	q := s.db.Model(&supplypooldomain.PoolPlan{}).Where("deleted_at IS NULL")
	if status := strings.TrimSpace(filter.Status); status != "" {
		q = q.Where("status = ?", status)
	}
	if filter.LocalSKUID > 0 {
		q = q.Where("local_sku_id = ?", filter.LocalSKUID)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		like := "%" + search + "%"
		q = q.Where("local_order_no LIKE ?", like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}

	var rows []supplypooldomain.PoolPlan
	err := q.Preload("Legs", func(db *gorm.DB) *gorm.DB {
		return db.Where("deleted_at IS NULL").Order("id ASC")
	}).Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error
	return rows, total, err
}

func (s *Store) CreatePlanWithInitialLegs(plan *supplypooldomain.PoolPlan, legs []supplypooldomain.PoolLeg) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&supplypooldomain.PoolPlan{}).
			Where("local_order_id = ? AND deleted_at IS NULL", plan.LocalOrderID).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return supplypoolcontract.ErrPlanAlreadyExists
		}
		now := time.Now()
		plan.CreatedAt = now
		plan.UpdatedAt = now
		if err := tx.Omit("Legs").Create(plan).Error; err != nil {
			return err
		}
		for i := range legs {
			legs[i].PlanID = plan.ID
			legs[i].CreatedAt = now
			legs[i].UpdatedAt = now
			if err := tx.Create(&legs[i]).Error; err != nil {
				return err
			}
		}
		plan.Legs = legs
		return nil
	})
}

func (s *Store) UpdatePlanFields(planID uint, expectedStatus string, updates map[string]interface{}) (bool, error) {
	q := s.db.Model(&supplypooldomain.PoolPlan{}).Where("id = ? AND deleted_at IS NULL", planID)
	if expectedStatus != "" {
		q = q.Where("status = ?", expectedStatus)
	}
	res := q.Updates(updates)
	return res.RowsAffected > 0, res.Error
}

func (s *Store) AppendPlanLegs(planID uint, legs []supplypooldomain.PoolLeg, nextSeq int, newCostTotal money.Amount) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		for i := range legs {
			legs[i].PlanID = planID
			legs[i].CreatedAt = now
			legs[i].UpdatedAt = now
			if err := tx.Create(&legs[i]).Error; err != nil {
				return err
			}
		}
		return tx.Model(&supplypooldomain.PoolPlan{}).
			Where("id = ? AND deleted_at IS NULL", planID).
			Updates(map[string]interface{}{
				"next_leg_seq":      nextSeq,
				"actual_cost_total": newCostTotal,
				"status":            supplypooldomain.PlanStatusAwaitingLegs,
				"shortage_reason":   "",
				"updated_at":        now,
			}).Error
	})
}

func (s *Store) GetLegByID(id uint) (*supplypooldomain.PoolLeg, error) {
	var row supplypooldomain.PoolLeg
	err := s.db.Where("deleted_at IS NULL").First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) GetLegByDownstreamOrderNo(downstreamOrderNo string) (*supplypooldomain.PoolLeg, error) {
	var row supplypooldomain.PoolLeg
	err := s.db.Where("downstream_order_no = ? AND deleted_at IS NULL", strings.TrimSpace(downstreamOrderNo)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) ListLegsByPlanID(planID uint) ([]supplypooldomain.PoolLeg, error) {
	var rows []supplypooldomain.PoolLeg
	err := s.db.Where("plan_id = ? AND deleted_at IS NULL", planID).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (s *Store) ListStalledLegs(status string, updatedBefore time.Time, limit int) ([]supplypooldomain.PoolLeg, error) {
	if limit <= 0 {
		limit = 200
	}
	var rows []supplypooldomain.PoolLeg
	err := s.db.Where("status = ? AND updated_at <= ? AND deleted_at IS NULL", status, updatedBefore).
		Order("updated_at ASC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

func (s *Store) UpdateLegStatus(legID uint, fromStatus, toStatus string, updates map[string]interface{}) (bool, error) {
	if updates == nil {
		updates = map[string]interface{}{}
	}
	updates["status"] = toStatus
	q := s.db.Model(&supplypooldomain.PoolLeg{}).Where("id = ? AND deleted_at IS NULL", legID)
	if fromStatus != "" {
		q = q.Where("status = ?", fromStatus)
	}
	res := q.Updates(updates)
	return res.RowsAffected > 0, res.Error
}
