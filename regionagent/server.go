package regionagent

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type HandlerConfig struct {
	RegionID string
	ExpectedClientSPIFFE string
	Executor LocalExecutor
}

type Handler struct {
	regionID string
	expectedClientSPIFFE string
	executor LocalExecutor
	slots chan struct{}
}

func NewHandler(config HandlerConfig) (*Handler, error) {
	if !validIdentifier(config.RegionID, 64) {
		return nil, errors.New("invalid region-agent region ID")
	}
	spiffe, err := url.Parse(config.ExpectedClientSPIFFE)
	if err != nil || spiffe.Scheme != "spiffe" || spiffe.Host == "" || spiffe.Path == "" ||
		spiffe.RawQuery != "" || spiffe.Fragment != "" {
		return nil, errors.New("invalid expected central SPIFFE identity")
	}
	if config.Executor == nil {
		return nil, errors.New("region-agent local executor is required")
	}
	return &Handler{
		regionID: config.RegionID,
		expectedClientSPIFFE: config.ExpectedClientSPIFFE,
		executor: config.Executor,
		slots: make(chan struct{}, 16),
	}, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		h.write(w, http.StatusServiceUnavailable, Response{OK: false, Code: "busy"})
		return
	}
	if r.Method != http.MethodPost {
		h.write(w, http.StatusMethodNotAllowed, Response{OK: false, Code: "method_not_allowed"})
		return
	}
	if r.URL.RawQuery != "" || r.URL.Fragment != "" {
		h.write(w, http.StatusBadRequest, Response{OK: false, Code: "invalid_request_target"})
		return
	}
	action, ok := actionForPath(r.URL.Path)
	if !ok {
		h.write(w, http.StatusNotFound, Response{OK: false, Code: "not_found"})
		return
	}
	if !h.authorizedPeer(r) {
		h.write(w, http.StatusUnauthorized, Response{OK: false, Code: "unauthorized_peer"})
		return
	}
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	if mediaType != "application/json" {
		h.write(w, http.StatusUnsupportedMediaType, Response{OK: false, Code: "content_type_required"})
		return
	}
	request, err := decodeRequest(io.LimitReader(r.Body, MaxRequestBytes+1))
	if err != nil {
		h.write(w, http.StatusBadRequest, Response{OK: false, Code: "invalid_request"})
		return
	}
	if request.RegionID != h.regionID {
		h.write(w, http.StatusForbidden, Response{OK: false, OperationID: request.OperationID, Code: "wrong_region"})
		return
	}
	if request.Action != action {
		h.write(w, http.StatusBadRequest, Response{OK: false, OperationID: request.OperationID, Code: "action_path_mismatch"})
		return
	}

	local, err := h.executor.Execute(r.Context(), LocalRequest{
		Version: request.Version,
		OperationID: request.OperationID,
		AccountID: request.AccountID,
		DeviceID: request.DeviceID,
		Action: request.Action,
	})
	if err != nil {
		h.write(w, http.StatusServiceUnavailable, Response{
			OK: false, RegionID: h.regionID, OperationID: request.OperationID,
			Code: "local_agent_unavailable",
		})
		return
	}
	if local.Version != ProtocolVersion ||
		(local.OperationID != "" && local.OperationID != request.OperationID) {
		h.write(w, http.StatusBadGateway, Response{
			OK: false, RegionID: h.regionID, OperationID: request.OperationID,
			Code: "invalid_local_response",
		})
		return
	}
	status := http.StatusOK
	if !local.OK {
		status = statusForLocalCode(local.Code)
	}
	h.write(w, status, Response{
		Version: ProtocolVersion,
		OK: local.OK,
		RegionID: h.regionID,
		OperationID: request.OperationID,
		State: local.State,
		ReservedIP: local.ReservedIP,
		PublicKey: local.PublicKey,
		Code: local.Code,
	})
}

func (h *Handler) authorizedPeer(r *http.Request) bool {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || len(r.TLS.VerifiedChains) == 0 {
		return false
	}
	for _, identity := range r.TLS.PeerCertificates[0].URIs {
		if identity != nil && identity.String() == h.expectedClientSPIFFE {
			return true
		}
	}
	return false
}

func (h *Handler) write(w http.ResponseWriter, status int, response Response) {
	response.Version = ProtocolVersion
	response.RegionID = h.regionID
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}

func actionForPath(path string) (Action, bool) {
	switch path {
	case "/v1/provisioning/prepare":
		return ActionPrepare, true
	case "/v1/provisioning/status":
		return ActionStatus, true
	case "/v1/provisioning/commit":
		return ActionCommit, true
	case "/v1/provisioning/abort":
		return ActionAbort, true
	default:
		return "", false
	}
}

func statusForLocalCode(code string) int {
	switch code {
	case "operation_not_found":
		return http.StatusNotFound
	case "operation_binding_conflict", "operation_id_conflict", "device_already_exists",
		"device_in_use", "region_capacity_full", "operation_state_conflict",
		"provisioning_action_not_enabled", "operation_reconciliation_required":
		return http.StatusConflict
	case "invalid_request":
		return http.StatusBadRequest
	default:
		return http.StatusServiceUnavailable
	}
}

var _ http.Handler = (*Handler)(nil)
