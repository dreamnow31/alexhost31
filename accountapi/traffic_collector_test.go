package accountapi

import (
	"context"
	"errors"
	"sync"
	"testing"
)

type fakeRegionalTrafficStore struct {
	bindings []RegionalTrafficBinding
	listErr error
	mu sync.Mutex
	samples []RegionalTrafficSample
}

func (s *fakeRegionalTrafficStore) ListActiveRegionalTrafficBindings(context.Context) ([]RegionalTrafficBinding, error) {
	return s.bindings, s.listErr
}

func (s *fakeRegionalTrafficStore) RecordRegionalTrafficSample(_ context.Context, sample RegionalTrafficSample) (RegionalTrafficDelta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.samples = append(s.samples, sample)
	return RegionalTrafficDelta{TotalBytes: sample.BillingDownBytes + sample.BillingUpBytes}, nil
}

type fakeRegionalTrafficAgent struct {
	statuses map[string]RegionalAccountStatus
	errors map[string]error
}

func (a fakeRegionalTrafficAgent) AccountStatus(_ context.Context, regionID, accountRef string) (RegionalAccountStatus, error) {
	key := regionID + "/" + accountRef
	if err := a.errors[key]; err != nil {
		return RegionalAccountStatus{}, err
	}
	return a.statuses[key], nil
}

func TestRegionalTrafficCollectorRecordsAuthenticatedCounterSnapshots(t *testing.T) {
	store := &fakeRegionalTrafficStore{bindings: []RegionalTrafficBinding{
		{BindingID: "binding-1", AccountID: "account-1", RegionID: "de-fra", RemoteAccountRef: "remote-1"},
		{BindingID: "binding-2", AccountID: "account-2", RegionID: "nl-ams", RemoteAccountRef: "remote-2"},
	}}
	agent := fakeRegionalTrafficAgent{statuses: map[string]RegionalAccountStatus{
		"de-fra/remote-1": {AccountRef: "remote-1", BillingDownBytes: 1200, BillingUpBytes: 3400},
	}, errors: map[string]error{
		"nl-ams/remote-2": errors.New("regional agent unavailable"),
	}}
	collector := &RegionalTrafficCollector{Store: store, Agent: agent, Concurrency: 2}
	count, err := collector.CollectOnce(context.Background())
	if count != 1 || err == nil {
		t.Fatalf("collected=%d err=%v, want one success and one reported failure", count, err)
	}
	if len(store.samples) != 1 {
		t.Fatalf("recorded samples=%d, want 1", len(store.samples))
	}
	sample := store.samples[0]
	if sample.BindingID != "binding-1" || sample.AccountID != "account-1" ||
		sample.RegionID != "de-fra" || sample.RemoteAccountRef != "remote-1" {
		t.Fatalf("unexpected traffic sample identity: %+v", sample)
	}
	if sample.BillingDownBytes != 1200 || sample.BillingUpBytes != 3400 || sample.ObservedAt.IsZero() {
		t.Fatalf("unexpected traffic counters: %+v", sample)
	}
}

func TestRegionalTrafficCollectorRejectsMismatchedAgentAccountReference(t *testing.T) {
	store := &fakeRegionalTrafficStore{bindings: []RegionalTrafficBinding{
		{BindingID: "binding-1", AccountID: "account-1", RegionID: "de-fra", RemoteAccountRef: "remote-1"},
	}}
	agent := fakeRegionalTrafficAgent{statuses: map[string]RegionalAccountStatus{
		"de-fra/remote-1": {AccountRef: "different-account", BillingDownBytes: 10, BillingUpBytes: 20},
	}}
	collector := &RegionalTrafficCollector{Store: store, Agent: agent}
	count, err := collector.CollectOnce(context.Background())
	if count != 0 || err == nil {
		t.Fatalf("collected=%d err=%v, want mismatch error", count, err)
	}
	if len(store.samples) != 0 {
		t.Fatal("mismatched regional account reference was recorded")
	}
}

func TestRegionalTrafficCollectorReportsBindingQueryFailure(t *testing.T) {
	store := &fakeRegionalTrafficStore{listErr: errors.New("database unavailable")}
	collector := &RegionalTrafficCollector{Store: store, Agent: fakeRegionalTrafficAgent{}}
	if count, err := collector.CollectOnce(context.Background()); count != 0 || err == nil {
		t.Fatalf("collected=%d err=%v, want database error", count, err)
	}
}
