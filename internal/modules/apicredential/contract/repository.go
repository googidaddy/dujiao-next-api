package contract

import (
	"time"

	apicredentialdomain "github.com/dujiao-next/internal/modules/apicredential/domain"
)

type ListFilter struct {
	Status   string
	UserID   uint
	Search   string
	Page     int
	PageSize int
}

type Repository interface {
	GetByID(id uint) (*apicredentialdomain.ApiCredential, error)
	GetByUserID(userID uint) (*apicredentialdomain.ApiCredential, error)
	GetAnyByUserID(userID uint) (*apicredentialdomain.ApiCredential, error)
	GetByApiKey(apiKey string) (*apicredentialdomain.ApiCredential, error)
	Create(credential *apicredentialdomain.ApiCredential) error
	Update(credential *apicredentialdomain.ApiCredential) error
	TouchLastUsedAt(id uint, at time.Time) error
	UpdateAny(credential *apicredentialdomain.ApiCredential) error
	Delete(id uint) error
	List(filter ListFilter) ([]apicredentialdomain.ApiCredential, int64, error)
}

// ApplicantEligibility 描述用户申请 API 凭证的门槛达标状态及可选文档入口。
type ApplicantEligibility struct {
	Eligible       bool   `json:"eligible"`
	Threshold      string `json:"threshold"`
	TotalSpent     string `json:"total_spent"`
	TotalRecharged string `json:"total_recharged"`
	ApiDocURL      string `json:"api_doc_url,omitempty"`
}

// PolicyProvider 在不耦合 user/settings 存储实现的前提下，计算申请门槛、解析目标用户与接入文档外链。
type PolicyProvider interface {
	EvaluateApplicant(userID uint, hasApprovedCredential bool) (ApplicantEligibility, error)
	ResolveTargetUser(userID uint, email string) (uint, error)
}
