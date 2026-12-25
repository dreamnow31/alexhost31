package accountapi

import (
	"errors"
	"testing"
)

func TestRegionalTrafficDelta(t *testing.T) {
	tests := []struct {
		name string
		uploaded, downloaded int64
		previousUploaded, previousDownloaded int64
		want int64
		wantErr error
	}{
		{name: "first cumulative sample", uploaded: 100, downloaded: 250, want: 350},
		{name: "incremental sample", uploaded: 180, downloaded: 400, previousUploaded: 100, previousDownloaded: 250, want: 230},
		{name: "unchanged cumulative sample", uploaded: 180, downloaded: 400, previousUploaded: 180, previousDownloaded: 400, want: 0},
		{name: "upload rollback", uploaded: 99, downloaded: 250, previousUploaded: 100, previousDownloaded: 250, wantErr: ErrRegionalTrafficConflict},
		{name: "download rollback", uploaded: 100, downloaded: 249, previousUploaded: 100, previousDownloaded: 250, wantErr: ErrRegionalTrafficConflict},
		{name: "directional sum overflow", uploaded: int64(^uint64(0) >> 1), downloaded: 1, wantErr: ErrRegionalTrafficInvalid},
		{name: "negative current counter", uploaded: -1, wantErr: ErrRegionalTrafficInvalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := regionalTrafficDelta(tc.uploaded, tc.downloaded, tc.previousUploaded, tc.previousDownloaded)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("delta = %d, want %d", got, tc.want)
			}
		})
	}
}
