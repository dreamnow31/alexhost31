package accountapi

import "testing"

func TestValidTarvisImportTransition(t *testing.T) {
	tests := []struct {
		name string
		from TarvisImportOperationState
		to   TarvisImportOperationState
		want bool
	}{
		{"receive then validate", TarvisImportReceived, TarvisImportValidated, true},
		{"validation failure", TarvisImportReceived, TarvisImportFailed, true},
		{"validated then stage", TarvisImportValidated, TarvisImportStaged, true},
		{"stage then provision", TarvisImportStaged, TarvisImportProvisioning, true},
		{"stage can roll back before provisioning", TarvisImportStaged, TarvisImportRolledBack, true},
		{"provision then verify", TarvisImportProvisioning, TarvisImportVerifying, true},
		{"uncertain provisioning requires compensation", TarvisImportProvisioning, TarvisImportCompensationRequired, true},
		{"verified then complete", TarvisImportVerifying, TarvisImportCompleted, true},
		{"verification failure requires compensation", TarvisImportVerifying, TarvisImportCompensationRequired, true},
		{"compensation can roll back", TarvisImportCompensationRequired, TarvisImportRolledBack, true},
		{"compensation can fail terminally", TarvisImportCompensationRequired, TarvisImportFailed, true},
		{"same state retry is idempotent", TarvisImportProvisioning, TarvisImportProvisioning, true},
		{"cannot skip validation", TarvisImportReceived, TarvisImportProvisioning, false},
		{"cannot complete before verification", TarvisImportStaged, TarvisImportCompleted, false},
		{"cannot reverse completed", TarvisImportCompleted, TarvisImportProvisioning, false},
		{"cannot mutate rolled back", TarvisImportRolledBack, TarvisImportFailed, false},
		{"unknown state rejected", TarvisImportOperationState("unknown"), TarvisImportValidated, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validTarvisImportTransition(tt.from, tt.to); got != tt.want {
				t.Fatalf("validTarvisImportTransition(%q, %q)=%v, want %v", tt.from, tt.to, got, tt.want)
			}
		})
	}
}
