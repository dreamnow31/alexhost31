package accountapi

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

type RegionalTrafficBinding struct {
	BindingID        string
	AccountID        string
	RegionID         string
	RemoteAccountRef string
}

type RegionalTrafficStore interface {
	ListActiveRegionalTrafficBindings(context.Context) ([]RegionalTrafficBinding, error)
	RecordRegionalTrafficSample(context.Context, RegionalTrafficSample) (RegionalTrafficDelta, error)
}

type RegionalTrafficAgent interface {
	AccountStatus(context.Context, string, string) (RegionalAccountStatus, error)
}

type RegionalTrafficCollector struct {
	Store       RegionalTrafficStore
	Agent       RegionalTrafficAgent
	Interval    time.Duration
	Concurrency int
	OnError     func(error)
	OnCollected func(int)
}

func (s *PostgresStore) ListActiveRegionalTrafficBindings(ctx context.Context) ([]RegionalTrafficBinding, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.id::text, b.account_id::text, b.region_id, b.remote_account_ref
		FROM vpn_account_bindings b
		JOIN regions r ON r.id=b.region_id
		WHERE b.status='active' AND r.is_enabled=TRUE
		ORDER BY b.region_id, b.account_id`)
	if err != nil {
		return nil, fmt.Errorf("list active regional traffic bindings: %w", err)
	}
	defer rows.Close()

	bindings := make([]RegionalTrafficBinding, 0)
	for rows.Next() {
		var binding RegionalTrafficBinding
		if err := rows.Scan(&binding.BindingID, &binding.AccountID, &binding.RegionID, &binding.RemoteAccountRef); err != nil {
			return nil, fmt.Errorf("read active regional traffic binding: %w", err)
		}
		bindings = append(bindings, binding)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active regional traffic bindings: %w", err)
	}
	return bindings, nil
}

func (c *RegionalTrafficCollector) CollectOnce(ctx context.Context) (int, error) {
	if c == nil || c.Store == nil || c.Agent == nil {
		return 0, errors.New("regional traffic collector is not configured")
	}
	bindings, err := c.Store.ListActiveRegionalTrafficBindings(ctx)
	if err != nil {
		return 0, err
	}
	concurrency := c.Concurrency
	if concurrency < 1 {
		concurrency = 8
	}
	if concurrency > 64 {
		concurrency = 64
	}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	collected := 0
	failures := make([]error, 0)

	for _, binding := range bindings {
		binding := binding
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				mu.Lock()
				failures = append(failures, ctx.Err())
				mu.Unlock()
				return
			}
			defer func() { <-sem }()

			status, err := c.Agent.AccountStatus(ctx, binding.RegionID, binding.RemoteAccountRef)
			if err != nil {
				mu.Lock()
				failures = append(failures, fmt.Errorf("read traffic counters for account %s in region %s: %w", binding.AccountID, binding.RegionID, err))
				mu.Unlock()
				return
			}
			if status.AccountRef != binding.RemoteAccountRef {
				mu.Lock()
				failures = append(failures, fmt.Errorf("regional agent returned account reference mismatch for binding %s", binding.BindingID))
				mu.Unlock()
				return
			}
			_, err = c.Store.RecordRegionalTrafficSample(ctx, RegionalTrafficSample{
				BindingID: binding.BindingID, AccountID: binding.AccountID,
				RegionID: binding.RegionID, RemoteAccountRef: binding.RemoteAccountRef,
				BillingDownBytes: status.BillingDownBytes, BillingUpBytes: status.BillingUpBytes,
				ObservedAt: time.Now().UTC(),
			})
			if err != nil {
				mu.Lock()
				failures = append(failures, fmt.Errorf("record traffic counters for binding %s: %w", binding.BindingID, err))
				mu.Unlock()
				return
			}
			mu.Lock()
			collected++
			mu.Unlock()
		}()
	}
	wg.Wait()
	return collected, errors.Join(failures...)
}

func (c *RegionalTrafficCollector) Run(ctx context.Context) error {
	if c == nil {
		return errors.New("regional traffic collector is nil")
	}
	interval := c.Interval
	if interval < 15*time.Second {
		interval = 30 * time.Second
	}
	run := func() {
		count, err := c.CollectOnce(ctx)
		if err != nil && c.OnError != nil {
			c.OnError(err)
		}
		if count > 0 && c.OnCollected != nil {
			c.OnCollected(count)
		}
	}
	run()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			run()
		}
	}
}
