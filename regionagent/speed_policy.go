package regionagent

import (
	"context"
	"net/http"
	"strings"
)

type LocalProvisioningExecutor interface {
	Execute(context.Context, LocalProvisioningRequest) (LocalProvisioningResponse, error)
}

type accountSpeedPolicyRequest struct {
	OperationID string  `json:"operation_id"`
	DeviceID    string  `json:"device_id"`
	SpeedMbps   *float64 `json:"speed_mbps"`
}

type accountSpeedPolicyResponse struct {
	AccountRef    string  `json:"account_ref"`
	OperationID   string  `json:"operation_id"`
	State         string  `json:"state"`
	SpeedMbps     float64 `json:"speed_mbps"`
	AppliedDevices *int   `json:"applied_devices,omitempty"`
}

func (h *Handler) setAccountSpeedLimit(w http.ResponseWriter, r *http.Request) {
	if h.speedPolicyClient == nil {
		writeError(w, http.StatusServiceUnavailable, "regional speed policy adapter is not configured")
		return
	}
	accountRef := r.PathValue("accountRef")
	if !validAccountRef(accountRef) {
		writeError(w, http.StatusBadRequest, "invalid account reference")
		return
	}
	accountRef = strings.ToLower(accountRef)
	var in accountSpeedPolicyRequest
	if decodeJSON(w, r, &in) != nil ||
		!configUUIDPattern.MatchString(in.OperationID) ||
		!validAccountRef(in.DeviceID) ||
		in.SpeedMbps == nil || validateLocalProvisioningSpeed(*in.SpeedMbps) != nil {
		writeError(w, http.StatusBadRequest, "invalid account speed policy request")
		return
	}
	in.OperationID = strings.ToLower(in.OperationID)
	in.DeviceID = strings.ToLower(in.DeviceID)

	request := LocalProvisioningRequest{
		Version:     localProvisioningClientProtocolVersion,
		OperationID: in.OperationID,
		AccountID:   accountRef,
		DeviceID:    in.DeviceID,
		SpeedMbps:   in.SpeedMbps,
		Action:      LocalProvisioningPrepare,
	}
	prepared, err := h.speedPolicyClient.Execute(r.Context(), request)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"message": "regional speed policy could not be prepared; retry with the same operation_id",
			"operation_id": in.OperationID,
			"retryable": true,
		})
		return
	}
	if prepared.Version != localProvisioningClientProtocolVersion ||
		prepared.OperationID != in.OperationID || prepared.SpeedMbps == nil ||
		*prepared.SpeedMbps != *in.SpeedMbps || prepared.AppliedDevices < 0 || prepared.AppliedDevices > 10000 {
		writeError(w, http.StatusBadGateway, "regional speed policy prepare returned an inconsistent result")
		return
	}
	switch prepared.State {
	case "committed":
		writeJSON(w, http.StatusOK, accountSpeedPolicyResponse{
			AccountRef: accountRef, OperationID: in.OperationID, State: prepared.State,
			SpeedMbps: *in.SpeedMbps, AppliedDevices: intPointer(prepared.AppliedDevices),
		})
		return
	case "aborted":
		writeError(w, http.StatusConflict, "speed policy operation was already aborted")
		return
	case "prepared", "committing":
		// Commit is deliberately retried with the same durable operation ID.
	default:
		writeError(w, http.StatusBadGateway, "regional speed policy returned an invalid prepared state")
		return
	}

	request.Action = LocalProvisioningCommit
	committed, err := h.speedPolicyClient.Execute(r.Context(), request)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"message": "regional speed policy commit is pending; retry with the same operation_id",
			"operation_id": in.OperationID,
			"retryable": true,
		})
		return
	}
	if committed.Version != localProvisioningClientProtocolVersion ||
		committed.State != "committed" || committed.OperationID != in.OperationID ||
		committed.SpeedMbps == nil || *committed.SpeedMbps != *in.SpeedMbps ||
		committed.AppliedDevices < 0 || committed.AppliedDevices > 10000 {
		writeError(w, http.StatusBadGateway, "regional speed policy commit returned an inconsistent result")
		return
	}
	writeJSON(w, http.StatusOK, accountSpeedPolicyResponse{
		AccountRef: accountRef, OperationID: in.OperationID, State: committed.State,
		SpeedMbps: *in.SpeedMbps, AppliedDevices: intPointer(committed.AppliedDevices),
	})
}


func intPointer(value int) *int { return &value }
