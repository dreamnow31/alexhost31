package accountapi

import (
	"testing"
	"time"
)

func validTarvisStageRequestForTest() TarvisImportStageRequest {
	var requestDigest, sourceDigest [32]byte
	requestDigest[0] = 1
	sourceDigest[0] = 2
	return TarvisImportStageRequest{
		TargetRegionID: "de-frankfurt",
		IdempotencyKey: "tarvis-validation-0001",
		RequestSHA256: requestDigest,
		SourceFormatVersion: 4,
		Clients: []TarvisImportStageClient{{
			TargetPlanID: "tarvis-basic",
			DurationDays: 30,
			SourceLabel: "Main client",
			DownloadSpeedKbps: 100,
			UploadSpeedKbps: 200,
			SourceRecordSHA256: sourceDigest,
			SourceStatus: "active",
			TrafficBytes: 1024,
			DownloadTrafficBytes: 700,
			UploadTrafficBytes: 324,
			QuotaMode: "split",
			DownloadQuotaBytes: tarvisInt64PointerForTest(4096),
			UploadQuotaBytes: tarvisInt64PointerForTest(2048),
			SpeedLimitMbps: tarvisIntPointerForTest(25),
		}},
	}
}

func TestValidateTarvisImportStageRequestAcceptsBoundedAllowlistedMetadata(t *testing.T) {
	if err := validateTarvisImportStageRequest(validTarvisStageRequestForTest()); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
}

func TestValidateTarvisImportStageRequestRejectsZeroSourceDigest(t *testing.T) {
	request := validTarvisStageRequestForTest()
	request.Clients[0].SourceRecordSHA256 = [32]byte{}
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("zero source-record digest was accepted")
	}
}

func TestValidateTarvisImportStageRequestRejectsOutOfRangeCountersAndQuotas(t *testing.T) {
	request := validTarvisStageRequestForTest()
	request.Clients[0].TrafficBytes = (int64(1) << 61)
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("oversized traffic counter was accepted")
	}

	request = validTarvisStageRequestForTest()
	tooLarge := int64(1_000_000_000_000_001)
	request.Clients[0].DownloadQuotaBytes = &tooLarge
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("oversized directional quota was accepted")
	}
}

func TestValidateTarvisImportStageRequestRejectsOutOfRangeExpiry(t *testing.T) {
	request := validTarvisStageRequestForTest()
	beforeEpoch := time.Unix(-1, 0).UTC()
	request.Clients[0].SourceExpiresAt = &beforeEpoch
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("pre-epoch expiry was accepted")
	}

	request = validTarvisStageRequestForTest()
	afterSupportedRange := time.Unix(253_402_300_800, 0).UTC()
	request.Clients[0].SourceExpiresAt = &afterSupportedRange
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("out-of-range expiry was accepted")
	}
}

func tarvisInt64PointerForTest(value int64) *int64 { return &value }
func tarvisIntPointerForTest(value int) *int { return &value }

func TestValidateTarvisImportStageRequestRejectsDuplicateSourceRecords(t *testing.T) {
	request := validTarvisStageRequestForTest()
	request.Clients = append(request.Clients, request.Clients[0])
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("duplicate source-record digest was accepted")
	}
}

func TestValidateTarvisImportStageRequestRequiresValidPlanAndDuration(t *testing.T) {
	request := validTarvisStageRequestForTest()
	request.Clients[0].TargetPlanID = "Invalid Plan"
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("invalid target plan ID was accepted")
	}

	request = validTarvisStageRequestForTest()
	request.Clients[0].DurationDays = 0
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("zero subscription duration was accepted")
	}

	request = validTarvisStageRequestForTest()
	request.Clients[0].DurationDays = 3651
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("excessive subscription duration was accepted")
	}
}

func TestValidateTarvisImportStageRequestRejectsUnsafeLabelsAndSpeeds(t *testing.T) {
	request := validTarvisStageRequestForTest()
	request.Clients[0].SourceLabel = "unsafe\nlabel"
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("control character in source label was accepted")
	}

	request = validTarvisStageRequestForTest()
	request.Clients[0].DownloadSpeedKbps = 10_000_001
	if err := validateTarvisImportStageRequest(request); err == nil {
		t.Fatal("excessive download speed was accepted")
	}
}
