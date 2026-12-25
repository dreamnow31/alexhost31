package accountapi

import "errors"

type TarvisImportOperationState string

const (
	TarvisImportReceived              TarvisImportOperationState = "received"
	TarvisImportValidated             TarvisImportOperationState = "validated"
	TarvisImportStaged                TarvisImportOperationState = "staged"
	TarvisImportProvisioning          TarvisImportOperationState = "provisioning"
	TarvisImportVerifying             TarvisImportOperationState = "verifying"
	TarvisImportCompleted             TarvisImportOperationState = "completed"
	TarvisImportCompensationRequired  TarvisImportOperationState = "compensation_required"
	TarvisImportRolledBack            TarvisImportOperationState = "rolled_back"
	TarvisImportFailed                TarvisImportOperationState = "failed"
)

var errInvalidTarvisImportTransition = errors.New("invalid TARVIS import operation state transition")

// validTarvisImportTransition is the central coordinator's monotonic state
// graph. A retry of the current state is idempotent; terminal states cannot
// transition to another state.
func validTarvisImportTransition(current, next TarvisImportOperationState) bool {
	if current == next && validTarvisImportState(current) {
		return true
	}
	switch current {
	case TarvisImportReceived:
		return next == TarvisImportValidated || next == TarvisImportFailed
	case TarvisImportValidated:
		return next == TarvisImportStaged || next == TarvisImportFailed
	case TarvisImportStaged:
		return next == TarvisImportProvisioning || next == TarvisImportRolledBack || next == TarvisImportFailed
	case TarvisImportProvisioning:
		return next == TarvisImportVerifying || next == TarvisImportCompensationRequired
	case TarvisImportVerifying:
		return next == TarvisImportCompleted || next == TarvisImportCompensationRequired
	case TarvisImportCompensationRequired:
		return next == TarvisImportRolledBack || next == TarvisImportFailed
	default:
		return false
	}
}

func validTarvisImportState(state TarvisImportOperationState) bool {
	switch state {
	case TarvisImportReceived, TarvisImportValidated, TarvisImportStaged,
		TarvisImportProvisioning, TarvisImportVerifying, TarvisImportCompleted,
		TarvisImportCompensationRequired, TarvisImportRolledBack, TarvisImportFailed:
		return true
	default:
		return false
	}
}
