package application

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/dujiao-next/internal/constants"
	apicredentialcontract "github.com/dujiao-next/internal/modules/apicredential/contract"
	apicredentialdomain "github.com/dujiao-next/internal/modules/apicredential/domain"
)

// Service API 凭证服务
type Service struct {
	credRepo apicredentialcontract.Repository
	policy   apicredentialcontract.PolicyProvider
}

// NewService 创建凭证服务
func NewService(credRepo apicredentialcontract.Repository) *Service {
	return &Service{credRepo: credRepo}
}

// SetPolicyProvider 注入申请门槛与文档外链判定器。
func (s *Service) SetPolicyProvider(policy apicredentialcontract.PolicyProvider) {
	if s == nil {
		return
	}
	s.policy = policy
}

// GetEligibility 计算用户当前是否满足 API 凭证申请门槛及可见文档外链。
func (s *Service) GetEligibility(userID uint, hasApprovedCredential bool) (apicredentialcontract.ApplicantEligibility, error) {
	if s == nil || s.policy == nil {
		return apicredentialcontract.ApplicantEligibility{
			Eligible:       true,
			Threshold:      "0.00",
			TotalSpent:     "0.00",
			TotalRecharged: "0.00",
		}, nil
	}
	return s.policy.EvaluateApplicant(userID, hasApprovedCredential)
}

func (s *Service) ensureApplyEligible(userID uint) error {
	if s == nil || s.policy == nil {
		return nil
	}
	elig, err := s.policy.EvaluateApplicant(userID, false)
	if err != nil {
		return err
	}
	if !elig.Eligible {
		return apicredentialcontract.ErrThresholdNotMet
	}
	return nil
}

// Apply 用户申请 API 对接权限
func (s *Service) Apply(userID uint) (*apicredentialdomain.ApiCredential, error) {
	existing, err := s.credRepo.GetAnyByUserID(userID)
	if err != nil {
		return nil, err
	}

	if existing != nil {
		if existing.DeletedAt != nil {
			if err := s.ensureApplyEligible(userID); err != nil {
				return nil, err
			}
			if err := resetApiCredentialForReapply(existing); err != nil {
				return nil, err
			}
			if err := s.credRepo.UpdateAny(existing); err != nil {
				return nil, err
			}
			return existing, nil
		}

		switch existing.Status {
		case constants.ApiCredentialStatusPendingReview:
			return nil, apicredentialcontract.ErrPendingExist
		case constants.ApiCredentialStatusApproved:
			return nil, apicredentialcontract.ErrExists
		case constants.ApiCredentialStatusRejected:
			if err := s.ensureApplyEligible(userID); err != nil {
				return nil, err
			}
			// 允许重新申请，并重置旧审批与凭证痕迹。
			if err := resetApiCredentialForReapply(existing); err != nil {
				return nil, err
			}
			if err := s.credRepo.Update(existing); err != nil {
				return nil, err
			}
			return existing, nil
		case constants.ApiCredentialStatusDisabled:
			return nil, apicredentialcontract.ErrExists
		}
	}

	if err := s.ensureApplyEligible(userID); err != nil {
		return nil, err
	}

	apiKey, err := generateRandomHex(32)
	if err != nil {
		return nil, err
	}
	cred := &apicredentialdomain.ApiCredential{
		UserID: userID,
		ApiKey: apiKey,
		Status: constants.ApiCredentialStatusPendingReview,
	}
	if err := s.credRepo.Create(cred); err != nil {
		return nil, err
	}
	return cred, nil
}

func resetApiCredentialForReapply(cred *apicredentialdomain.ApiCredential) error {
	apiKey, err := generateRandomHex(32)
	if err != nil {
		return err
	}
	cred.ApiKey = apiKey
	cred.ApiSecret = ""
	cred.Status = constants.ApiCredentialStatusPendingReview
	cred.RejectReason = ""
	cred.ApprovedAt = nil
	cred.LastUsedAt = nil
	cred.IsActive = false
	cred.IPWhitelist = []string{}
	cred.DeletedAt = nil
	return nil
}

// Approve admin 审核通过
func (s *Service) Approve(id uint) (*apicredentialdomain.ApiCredential, string, error) {
	cred, err := s.credRepo.GetByID(id)
	if err != nil {
		return nil, "", err
	}
	if cred == nil {
		return nil, "", apicredentialcontract.ErrNotFound
	}

	apiKey, err := generateRandomHex(32)
	if err != nil {
		return nil, "", err
	}
	apiSecret, err := generateRandomHex(64)
	if err != nil {
		return nil, "", err
	}

	now := time.Now()
	cred.ApiKey = apiKey
	cred.ApiSecret = apiSecret
	cred.Status = constants.ApiCredentialStatusApproved
	cred.ApprovedAt = &now
	cred.IsActive = true
	cred.RejectReason = ""
	if cred.IPWhitelist == nil {
		cred.IPWhitelist = []string{}
	}

	if err := s.credRepo.Update(cred); err != nil {
		return nil, "", err
	}

	return cred, apiSecret, nil
}

// Reject admin 审核拒绝
func (s *Service) Reject(id uint, reason string) error {
	cred, err := s.credRepo.GetByID(id)
	if err != nil {
		return err
	}
	if cred == nil {
		return apicredentialcontract.ErrNotFound
	}

	cred.Status = constants.ApiCredentialStatusRejected
	cred.RejectReason = reason
	return s.credRepo.Update(cred)
}

// SetActive 启用/禁用
func (s *Service) SetActive(id uint, active bool) error {
	cred, err := s.credRepo.GetByID(id)
	if err != nil {
		return err
	}
	if cred == nil {
		return apicredentialcontract.ErrNotFound
	}
	if cred.Status != constants.ApiCredentialStatusApproved {
		return apicredentialcontract.ErrNotApproved
	}

	cred.IsActive = active
	return s.credRepo.Update(cred)
}

// SetActiveByUserID 用户自行启用/禁用
func (s *Service) SetActiveByUserID(userID uint, active bool) error {
	cred, err := s.credRepo.GetByUserID(userID)
	if err != nil {
		return err
	}
	if cred == nil {
		return apicredentialcontract.ErrNotFound
	}
	if cred.Status != constants.ApiCredentialStatusApproved {
		return apicredentialcontract.ErrNotApproved
	}

	cred.IsActive = active
	return s.credRepo.Update(cred)
}

// Regenerate 重新生成 Secret
func (s *Service) Regenerate(id uint) (string, error) {
	cred, err := s.credRepo.GetByID(id)
	if err != nil {
		return "", err
	}
	if cred == nil {
		return "", apicredentialcontract.ErrNotFound
	}
	if cred.Status != constants.ApiCredentialStatusApproved {
		return "", apicredentialcontract.ErrNotApproved
	}

	newSecret, err := generateRandomHex(64)
	if err != nil {
		return "", err
	}

	cred.ApiSecret = newSecret
	if err := s.credRepo.Update(cred); err != nil {
		return "", err
	}
	return newSecret, nil
}

// RegenerateByUserID 用户重新生成 Secret
func (s *Service) RegenerateByUserID(userID uint) (string, error) {
	cred, err := s.credRepo.GetByUserID(userID)
	if err != nil {
		return "", err
	}
	if cred == nil {
		return "", apicredentialcontract.ErrNotFound
	}
	return s.Regenerate(cred.ID)
}

// GetByUserID 获取用户的凭证
func (s *Service) GetByUserID(userID uint) (*apicredentialdomain.ApiCredential, error) {
	cred, err := s.credRepo.GetByUserID(userID)
	if err != nil || cred == nil {
		return cred, err
	}
	if cred.IPWhitelist == nil {
		cred.IPWhitelist = []string{}
	}
	return cred, nil
}

// GetByID 根据 ID 获取凭证
func (s *Service) GetByID(id uint) (*apicredentialdomain.ApiCredential, error) {
	cred, err := s.credRepo.GetByID(id)
	if err != nil || cred == nil {
		return cred, err
	}
	if cred.IPWhitelist == nil {
		cred.IPWhitelist = []string{}
	}
	return cred, nil
}

// List 列表查询
func (s *Service) List(filter apicredentialcontract.ListFilter) ([]apicredentialdomain.ApiCredential, int64, error) {
	items, total, err := s.credRepo.List(filter)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		if items[i].IPWhitelist == nil {
			items[i].IPWhitelist = []string{}
		}
	}
	return items, total, nil
}

// SetIPWhitelist 管理员更新指定 API 凭证的公网出口 IP 白名单。
func (s *Service) SetIPWhitelist(id uint, entries []string) ([]string, error) {
	normalized, err := apicredentialcontract.NormalizePublicIPWhitelist(entries)
	if err != nil {
		return nil, err
	}
	cred, err := s.credRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if cred == nil {
		return nil, apicredentialcontract.ErrNotFound
	}
	if cred.Status != constants.ApiCredentialStatusApproved {
		return nil, apicredentialcontract.ErrNotApproved
	}
	cred.IPWhitelist = normalized
	if err := s.credRepo.Update(cred); err != nil {
		return nil, err
	}
	return normalized, nil
}

// SetIPWhitelistByUserID 用户更新本人已审批 API 凭证的公网出口 IP 白名单。
func (s *Service) SetIPWhitelistByUserID(userID uint, entries []string) ([]string, error) {
	normalized, err := apicredentialcontract.NormalizePublicIPWhitelist(entries)
	if err != nil {
		return nil, err
	}
	cred, err := s.credRepo.GetByUserID(userID)
	if err != nil {
		return nil, err
	}
	if cred == nil {
		return nil, apicredentialcontract.ErrNotFound
	}
	if cred.Status != constants.ApiCredentialStatusApproved {
		return nil, apicredentialcontract.ErrNotApproved
	}
	cred.IPWhitelist = normalized
	if err := s.credRepo.Update(cred); err != nil {
		return nil, err
	}
	return normalized, nil
}

// Delete 删除凭证
func (s *Service) Delete(id uint) error {
	return s.credRepo.Delete(id)
}

// SetOverrideAgentTier 为指定 API 凭证设置或清除手动锁定的代理等级（nil 表示恢复按消费/充值自动晋升）。
func (s *Service) SetOverrideAgentTier(id uint, tierID *uint) error {
	cred, err := s.credRepo.GetByID(id)
	if err != nil {
		return err
	}
	if cred == nil {
		return apicredentialcontract.ErrNotFound
	}
	if tierID != nil && *tierID == 0 {
		tierID = nil
	}
	cred.OverrideAgentTierID = tierID
	return s.credRepo.Update(cred)
}

func generateRandomHex(byteLen int) (string, error) {
	b := make([]byte, byteLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
