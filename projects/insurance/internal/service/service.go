package service

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/yz1qaq/asterflow/projects/insurance/internal/domain"
)

var (
	ErrNotFound          = errors.New("insurance resource not found")
	ErrInvalidTransition = errors.New("invalid claim state transition")
	ErrDecisionGuard     = errors.New("claim decision rejected by deterministic guard")
	ErrIdempotencyKey    = errors.New("idempotency_key is required")
)

const fraudHumanReviewThreshold = 0.70

type Service struct {
	mu                 sync.RWMutex
	PoliciesData       map[string]domain.Policy            `json:"policies"`
	UnderwritingData   map[string]domain.UnderwritingCase  `json:"underwriting"`
	ClaimsData         map[string]domain.Claim             `json:"claims"`
	FraudData          map[string]domain.FraudAssessment   `json:"fraud"`
	DecisionsData      map[string]domain.ClaimDecision     `json:"decisions"`
	InvestigationsData map[string]domain.InvestigationCase `json:"investigations"`
	idempotency        map[string]any
}

//go:embed seed.json
var Seed []byte

func Load(data []byte) (*Service, error) {
	svc := &Service{idempotency: make(map[string]any)}
	if err := json.Unmarshal(data, svc); err != nil {
		return nil, err
	}
	return svc, nil
}

func NewSeeded() *Service {
	s, err := Load(Seed)
	if err != nil {
		panic(err)
	}
	return s
}

func (s *Service) Snapshot() ([]byte, error) { return json.Marshal(s) }

func (s *Service) GetUnderwritingCase(id string) (domain.UnderwritingCase, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.UnderwritingData[id]
	if !ok {
		return domain.UnderwritingCase{}, ErrNotFound
	}
	return item, nil
}

func (s *Service) AssessUnderwriting(id string) (domain.UnderwritingAssessment, error) {
	item, err := s.GetUnderwritingCase(id)
	if err != nil {
		return domain.UnderwritingAssessment{}, err
	}
	assessment := domain.UnderwritingAssessment{
		CaseID: item.ID, RiskLevel: "standard", RecommendedAction: "approve",
		RecommendedPremium: item.BasePremium, RuleSet: "auto-underwriting-2026.08",
	}
	if item.PriorClaimCount >= 3 || item.VehicleAgeYears >= 8 {
		assessment.RiskLevel = "high"
		assessment.RecommendedAction = "refer_manual_underwriting"
		assessment.RecommendedPremium = item.RecommendedPremium
		assessment.ReasonCodes = append([]string(nil), item.RiskFactors...)
	}
	return assessment, nil
}

type UnderwritingDecisionRequest struct {
	CaseID, Decision, IdempotencyKey string
	Premium                          float64
	ReasonCodes                      []string
	DryRun                           bool
}

func (s *Service) ApproveUnderwriting(req UnderwritingDecisionRequest) (domain.UnderwritingCase, error) {
	if req.IdempotencyKey == "" {
		return domain.UnderwritingCase{}, ErrIdempotencyKey
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.idempotency["underwriting:"+req.IdempotencyKey]; ok {
		return cached.(domain.UnderwritingCase), nil
	}
	item, ok := s.UnderwritingData[req.CaseID]
	if !ok {
		return domain.UnderwritingCase{}, ErrNotFound
	}
	if item.Status != "referred" || req.Decision != "approve" || req.Premium < item.BasePremium {
		return domain.UnderwritingCase{}, ErrDecisionGuard
	}
	item.Status = "approved"
	item.RecommendedPremium = req.Premium
	if req.DryRun {
		return item, nil
	}
	s.UnderwritingData[item.ID] = item
	s.idempotency["underwriting:"+req.IdempotencyKey] = item
	return item, nil
}

func completeDocuments(checksum string) []domain.ClaimDocument {
	return []domain.ClaimDocument{{Type: "accident_report", Status: "verified", Checksum: checksum + "-report"}, {Type: "damage_photo", Status: "verified", Checksum: checksum + "-image"}, {Type: "repair_invoice", Status: "verified", Checksum: checksum + "-invoice"}}
}

func (s *Service) GetPolicy(id string) (domain.Policy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.PoliciesData[id]
	if !ok {
		return domain.Policy{}, ErrNotFound
	}
	return item, nil
}

func (s *Service) GetClaim(id string) (domain.Claim, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.ClaimsData[id]
	if !ok {
		return domain.Claim{}, ErrNotFound
	}
	return item, nil
}

func (s *Service) EvaluateCoverage(claimID string) (domain.CoverageAssessment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	claim, ok := s.ClaimsData[claimID]
	if !ok {
		return domain.CoverageAssessment{}, ErrNotFound
	}
	policy, ok := s.PoliciesData[claim.PolicyID]
	if !ok {
		return domain.CoverageAssessment{}, ErrNotFound
	}
	result := domain.CoverageAssessment{ClaimID: claim.ID, Currency: claim.Currency, ProductVersion: policy.Version}
	if policy.Status != "active" {
		result.ReasonCodes = append(result.ReasonCodes, "POLICY_INACTIVE")
		return result, nil
	}
	if claim.EventAt.Before(policy.EffectiveAt) || claim.EventAt.After(policy.ExpiresAt) {
		result.ReasonCodes = append(result.ReasonCodes, "EVENT_OUTSIDE_COVERAGE_PERIOD")
		return result, nil
	}
	coverage := policy.Coverages[0]
	result.Eligible, result.CoverageCode, result.Deductible = true, coverage.Code, coverage.Deductible
	result.MaxPayable = math.Max(0, math.Min(claim.ClaimedAmount, coverage.Limit)-coverage.Deductible)
	result.ReasonCodes = []string{"COVERED_COLLISION", "DEDUCTIBLE_APPLIED"}
	return result, nil
}

func (s *Service) FraudFeatures(claimID string) (domain.FraudAssessment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.FraudData[claimID]
	if !ok {
		return domain.FraudAssessment{}, ErrNotFound
	}
	return item, nil
}

type RequestDocumentsRequest struct {
	ClaimID        string
	Documents      []string
	IdempotencyKey string
	DryRun         bool
}

func (s *Service) RequestDocuments(req RequestDocumentsRequest) (domain.Claim, error) {
	if req.IdempotencyKey == "" {
		return domain.Claim{}, ErrIdempotencyKey
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.idempotency["docs:"+req.IdempotencyKey]; ok {
		return cached.(domain.Claim), nil
	}
	claim, ok := s.ClaimsData[req.ClaimID]
	if !ok {
		return domain.Claim{}, ErrNotFound
	}
	if claim.Status != domain.ClaimAssessing || len(req.Documents) == 0 {
		return domain.Claim{}, ErrInvalidTransition
	}
	claim.Status, claim.MissingDocument = domain.ClaimCollectingDocs, append([]string(nil), req.Documents...)
	if req.DryRun {
		return claim, nil
	}
	s.ClaimsData[claim.ID] = claim
	s.idempotency["docs:"+req.IdempotencyKey] = claim
	return claim, nil
}

type ClaimActionRequest struct {
	ClaimID, Reason, IdempotencyKey string
	ApprovedAmount                  float64
	ReasonCodes                     []string
	DryRun                          bool
}

func (s *Service) HoldClaim(req ClaimActionRequest) (domain.Claim, error) {
	if req.IdempotencyKey == "" {
		return domain.Claim{}, ErrIdempotencyKey
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.idempotency["hold:"+req.IdempotencyKey]; ok {
		return cached.(domain.Claim), nil
	}
	claim, ok := s.ClaimsData[req.ClaimID]
	if !ok {
		return domain.Claim{}, ErrNotFound
	}
	risk := s.FraudData[claim.ID]
	if claim.Status != domain.ClaimAssessing || risk.RiskScore < fraudHumanReviewThreshold {
		return domain.Claim{}, ErrDecisionGuard
	}
	claim.Status = domain.ClaimSuspectedFraud
	if req.DryRun {
		return claim, nil
	}
	s.ClaimsData[claim.ID] = claim
	s.idempotency["hold:"+req.IdempotencyKey] = claim
	return claim, nil
}

func (s *Service) ApproveClaim(req ClaimActionRequest) (domain.ClaimDecision, error) {
	if req.IdempotencyKey == "" {
		return domain.ClaimDecision{}, ErrIdempotencyKey
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.idempotency["approve:"+req.IdempotencyKey]; ok {
		return cached.(domain.ClaimDecision), nil
	}
	claim, ok := s.ClaimsData[req.ClaimID]
	if !ok {
		return domain.ClaimDecision{}, ErrNotFound
	}
	if claim.Status != domain.ClaimAssessing {
		return domain.ClaimDecision{}, ErrInvalidTransition
	}
	risk := s.FraudData[claim.ID]
	if risk.RiskScore >= fraudHumanReviewThreshold {
		return domain.ClaimDecision{}, ErrDecisionGuard
	}
	policy := s.PoliciesData[claim.PolicyID]
	if claim.EventAt.Before(policy.EffectiveAt) || len(policy.Coverages) == 0 {
		return domain.ClaimDecision{}, ErrDecisionGuard
	}
	coverage := policy.Coverages[0]
	maxPayable := math.Max(0, math.Min(claim.ClaimedAmount, coverage.Limit)-coverage.Deductible)
	if req.ApprovedAmount <= 0 || req.ApprovedAmount > maxPayable {
		return domain.ClaimDecision{}, ErrDecisionGuard
	}
	claim.Status = domain.ClaimApproved
	decisionID := fmt.Sprintf("DEC-%04d", len(s.DecisionsData)+1)
	if req.DryRun {
		decisionID = "DEC-DRY-RUN"
	}
	decision := domain.ClaimDecision{ID: decisionID, ClaimID: claim.ID, Decision: "approved", ApprovedAmount: req.ApprovedAmount, Currency: claim.Currency, ReasonCodes: append([]string(nil), req.ReasonCodes...), CreatedAt: time.Now().UTC()}
	if req.DryRun {
		return decision, nil
	}
	s.ClaimsData[claim.ID] = claim
	s.DecisionsData[decision.ID] = decision
	s.idempotency["approve:"+req.IdempotencyKey] = decision
	return decision, nil
}

func (s *Service) OpenInvestigation(req ClaimActionRequest) (domain.InvestigationCase, error) {
	if req.IdempotencyKey == "" {
		return domain.InvestigationCase{}, ErrIdempotencyKey
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.idempotency["investigation:"+req.IdempotencyKey]; ok {
		return cached.(domain.InvestigationCase), nil
	}
	claim, ok := s.ClaimsData[req.ClaimID]
	if !ok {
		return domain.InvestigationCase{}, ErrNotFound
	}
	if claim.Status != domain.ClaimSuspectedFraud && !(req.DryRun && claim.Status == domain.ClaimAssessing && s.FraudData[claim.ID].RiskScore >= fraudHumanReviewThreshold) {
		return domain.InvestigationCase{}, ErrInvalidTransition
	}
	risk := s.FraudData[claim.ID]
	itemID := fmt.Sprintf("INV-%04d", len(s.InvestigationsData)+1)
	if req.DryRun {
		itemID = "INV-DRY-RUN"
	}
	item := domain.InvestigationCase{ID: itemID, ClaimID: claim.ID, Signals: append([]string(nil), risk.Signals...), Status: "open", CreatedAt: time.Now().UTC()}
	if req.DryRun {
		return item, nil
	}
	s.InvestigationsData[item.ID] = item
	s.idempotency["investigation:"+req.IdempotencyKey] = item
	return item, nil
}
