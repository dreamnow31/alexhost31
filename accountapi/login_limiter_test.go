package accountapi

import (
	"fmt"
	"testing"
	"time"
)

func TestLoginLimiterBoundsDistinctIPState(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	for i := 0; i < maxLoginLimiterEntries; i++ {
		limiter.attempts[fmt.Sprintf("192.0.2.%d", i)] = attemptState{count: 1, start: now}
	}
	limiter.fail("198.51.100.1")
	if got := len(limiter.attempts); got != maxLoginLimiterEntries {
		t.Fatalf("limiter entries=%d, want cap %d", got, maxLoginLimiterEntries)
	}
	if _, ok := limiter.attempts["198.51.100.1"]; ok {
		t.Fatal("new IP state should not be allocated while the map is full of live entries")
	}
}

func TestLoginLimiterReclaimsExpiredEntriesAtCapacity(t *testing.T) {
	limiter := newLoginLimiter()
	expired := time.Now().Add(-16 * time.Minute)
	for i := 0; i < maxLoginLimiterEntries; i++ {
		limiter.attempts[fmt.Sprintf("192.0.2.%d", i)] = attemptState{count: 1, start: expired}
	}
	limiter.fail("198.51.100.2")
	if got := len(limiter.attempts); got != 1 {
		t.Fatalf("limiter entries=%d, want 1 after stale entries are reclaimed", got)
	}
	if _, ok := limiter.attempts["198.51.100.2"]; !ok {
		t.Fatal("new IP state was not allocated after stale entries were reclaimed")
	}
}

func TestLoginLimiterOverflowBucketsThrottleNewIPs(t *testing.T) {
 limiter:=newLoginLimiter()
 now:=time.Now()
 for i:=0;i<maxLoginLimiterEntries;i++ {
  limiter.attempts[fmt.Sprintf("192.0.2.%d",i)]=attemptState{count:1,start:now}
 }
 ip:="198.51.100.44"
 for i:=0;i<5;i++ { limiter.fail(ip) }
 if len(limiter.attempts)!=maxLoginLimiterEntries { t.Fatalf("per-IP entries=%d, want cap %d",len(limiter.attempts),maxLoginLimiterEntries) }
 if _,blocked:=limiter.blocked(ip); !blocked { t.Fatal("overflow IP should be throttled after five failures") }
 limiter.success(ip)
 if _,blocked:=limiter.blocked(ip); !blocked { t.Fatal("successful request must not clear a shared overflow bucket") }
}

func TestLoginLimiterOverflowStorageIsFixedSize(t *testing.T) {
 limiter:=newLoginLimiter()
 now:=time.Now()
 for i:=0;i<maxLoginLimiterEntries;i++ {
  limiter.attempts[fmt.Sprintf("192.0.2.%d",i)]=attemptState{count:1,start:now}
 }
 for i:=0;i<10000;i++ { limiter.fail(fmt.Sprintf("198.51.%d.%d",i/256,i%256)) }
 if len(limiter.attempts)!=maxLoginLimiterEntries { t.Fatalf("per-IP entries=%d, want cap %d",len(limiter.attempts),maxLoginLimiterEntries) }
 if len(limiter.overflow)!=loginLimiterOverflowBuckets { t.Fatalf("overflow buckets=%d, want %d",len(limiter.overflow),loginLimiterOverflowBuckets) }
}

func TestLoginLimiterOverflowCooldownSurvivesFreedCapacity(t *testing.T) {
 limiter:=newLoginLimiter()
 now:=time.Now()
 for i:=0;i<maxLoginLimiterEntries;i++ {
  limiter.attempts[fmt.Sprintf("192.0.2.%d",i)]=attemptState{count:1,start:now}
 }
 ip:="198.51.100.45"
 for i:=0;i<5;i++ { limiter.fail(ip) }
 delete(limiter.attempts,"192.0.2.0")
 if _,blocked:=limiter.blocked(ip); !blocked { t.Fatal("overflow cooldown must remain active after a per-IP slot is freed") }
 limiter.fail(ip)
 if _,blocked:=limiter.blocked(ip); !blocked { t.Fatal("additional failures must not bypass active overflow cooldown") }
}
